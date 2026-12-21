package tradedocs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
)

// Document statuses.
const (
	Missing   = "missing" // required, nothing handed in yet (checklist only)
	Submitted = "submitted"
	Accepted  = "accepted"
	Rejected  = "rejected"
)

// Errors the API maps to 4xx.
var (
	ErrNotFound = errors.New("document not found")
	ErrState    = errors.New("not allowed in the document's or deal's current state")
	ErrInvalid  = errors.New("invalid document")
)

// Deals is the escrow layer as the register needs it (escrow.Provider satisfies it).
type Deals interface {
	Status(ctx context.Context, id string) (escrow.Deal, error)
	ConfirmMilestone(ctx context.Context, id string, m escrow.Milestone) (escrow.Deal, error)
}

// Service is the document register, kept in the ledger database.
type Service struct {
	DB    *sql.DB
	Deals Deals
	Now   func() time.Time
}

// Input is a document the seller hands in. The file stays with the parties; FarmExc keeps its
// SHA-256 fingerprint so anyone holding the file can prove it is the one that was accepted.
type Input struct {
	Type     string `json:"type"`
	Issuer   string `json:"issuer"`
	Number   string `json:"number"`
	IssuedOn string `json:"issuedOn"` // YYYY-MM-DD
	SHA256   string `json:"sha256"`
}

// Document is a registered document.
type Document struct {
	ID          int64  `json:"id"`
	DealID      string `json:"dealId"`
	Type        string `json:"type"`
	Issuer      string `json:"issuer"`
	Number      string `json:"number"`
	IssuedOn    string `json:"issuedOn"`
	SHA256      string `json:"sha256"`
	SubmittedBy string `json:"submittedBy"`
	SubmittedMs int64  `json:"submittedMs"`
	Status      string `json:"status"`
	DecidedBy   string `json:"decidedBy,omitempty"`
	DecidedMs   int64  `json:"decidedMs,omitempty"`
	Note        string `json:"note,omitempty"`
}

// Item is one line of a deal's document checklist.
type Item struct {
	DocType
	Reason   string    `json:"reason,omitempty"`
	Required bool      `json:"required"` // release waits for it
	Status   string    `json:"status"`   // missing | submitted | accepted | rejected
	Released bool      `json:"inEscrow"` // the escrow has recorded it as a passed milestone
	Document *Document `json:"document,omitempty"`
}

// Checklist is a deal's documents: what is required, what was handed in, and whether release
// is still waiting on any of them.
type Checklist struct {
	DealID       string           `json:"dealId"`
	Buyer        string           `json:"buyer"`
	Seller       string           `json:"seller"`
	EscrowStatus escrow.Status    `json:"escrowStatus"`
	Corridor     *escrow.Corridor `json:"corridor,omitempty"`
	Items        []Item           `json:"items"`
	// Waiting lists the required documents not yet accepted; empty = documents do not hold up
	// release.
	Waiting []string `json:"waiting"`
	// History holds every document handed in, rejected ones included, newest first.
	History []Document `json:"history"`
}

var (
	textRe   = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,:;'&()/#+_-]{2,120}$`)
	numberRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ./:_-]{0,63}$`)
	dateRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
	noteRe   = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,:;'&()/#%+_-]{3,240}$`)
)

func invalid(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...)) }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Validate checks and normalises an input against today's date.
func Validate(in Input, today time.Time) (Input, error) {
	in.Type = strings.TrimSpace(in.Type)
	if _, ok := Doc(in.Type); !ok {
		return in, invalid("type must be one of the document types in GET /api/v1/trade-docs/catalog")
	}
	in.Issuer = strings.Join(strings.Fields(in.Issuer), " ")
	if !textRe.MatchString(in.Issuer) {
		return in, invalid("issuer must be 2-120 letters, digits, spaces or basic punctuation")
	}
	in.Number = strings.TrimSpace(in.Number)
	if !numberRe.MatchString(in.Number) {
		return in, invalid("number must be 1-64 letters, digits, spaces, '.', '/', ':', '_' or '-'")
	}
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	if !sha256Re.MatchString(in.SHA256) {
		return in, invalid("sha256 must be the file's SHA-256 fingerprint: 64 hexadecimal characters")
	}
	if !dateRe.MatchString(in.IssuedOn) {
		return in, invalid("issuedOn must be a date YYYY-MM-DD")
	}
	d, err := time.Parse("2006-01-02", in.IssuedOn)
	if err != nil {
		return in, invalid("issuedOn must be a real date")
	}
	if d.After(today.UTC().Add(24 * time.Hour)) {
		return in, invalid("issuedOn cannot be in the future")
	}
	if d.Before(today.UTC().AddDate(-2, 0, 0)) {
		return in, invalid("issuedOn is more than two years ago")
	}
	return in, nil
}

const cols = `id, deal_id, doc_type, issuer, number, issued_on, sha256, submitted_by, submitted_ms, status, decided_by,
	coalesce(decided_ms, 0), note`

type scanner interface{ Scan(...any) error }

func scan(r scanner) (Document, error) {
	var d Document
	err := r.Scan(&d.ID, &d.DealID, &d.Type, &d.Issuer, &d.Number, &d.IssuedOn, &d.SHA256, &d.SubmittedBy, &d.SubmittedMs,
		&d.Status, &d.DecidedBy, &d.DecidedMs, &d.Note)
	return d, err
}

// Role is the account's side of the deal: "buyer", "seller" or "".
func Role(d escrow.Deal, account string) string {
	switch account {
	case d.Seller:
		return "seller"
	case d.Buyer:
		return "buyer"
	}
	return ""
}

// Submit registers a document for the deal. actor is the seller (or "operator:<name>" filing on
// the seller's behalf). A type may have one live document; after a rejection the seller hands
// in a corrected one.
func (s *Service) Submit(ctx context.Context, dealID, actor string, in Input) (Document, error) {
	deal, err := s.Deals.Status(ctx, dealID)
	if err != nil {
		return Document{}, err
	}
	if deal.Status.Final() {
		return Document{}, fmt.Errorf("%w: the deal is %s", ErrState, deal.Status)
	}
	if in, err = Validate(in, s.now()); err != nil {
		return Document{}, err
	}
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback()
	var live int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM trade_documents WHERE deal_id = $1 AND doc_type = $2 AND status <> 'rejected'`,
		dealID, in.Type).Scan(&live); err != nil {
		return Document{}, err
	}
	if live > 0 {
		return Document{}, fmt.Errorf("%w: a %s is already handed in for this deal; it must be rejected before another is", ErrState, in.Type)
	}
	doc, err := scan(tx.QueryRowContext(ctx, `INSERT INTO trade_documents
		(deal_id, doc_type, issuer, number, issued_on, sha256, submitted_by, submitted_ms, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'submitted') RETURNING `+cols,
		dealID, in.Type, in.Issuer, in.Number, in.IssuedOn, in.SHA256, actor, now))
	if err != nil {
		return Document{}, err
	}
	if err := event(ctx, tx, doc.ID, now, actor, Submitted, ""); err != nil {
		return Document{}, err
	}
	return doc, tx.Commit()
}

func event(ctx context.Context, tx *sql.Tx, id, ts int64, actor, action, note string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO trade_document_events (doc_id, ts_ms, actor, action, note) VALUES ($1, $2, $3, $4, $5)`,
		id, ts, actor, action, note)
	return err
}

// Decide accepts or rejects a handed-in document. actor is the buyer or an operator. A rejection
// needs a note telling the seller what to fix. An accepted required document is confirmed as a
// passed escrow milestone (now if the escrow is funded, otherwise by Sync once it is).
func (s *Service) Decide(ctx context.Context, dealID string, id int64, actor string, accept bool, note string) (Document, error) {
	note = strings.Join(strings.Fields(note), " ")
	if note != "" && (!noteRe.MatchString(note) || utf8.RuneCountInString(note) > 240) {
		return Document{}, invalid("note must be 3-240 letters, digits, spaces or basic punctuation")
	}
	if !accept && note == "" {
		return Document{}, invalid("a rejection needs a note telling the seller what to fix")
	}
	deal, err := s.Deals.Status(ctx, dealID)
	if err != nil {
		return Document{}, err
	}
	if deal.Status.Final() {
		return Document{}, fmt.Errorf("%w: the deal is %s", ErrState, deal.Status)
	}
	status := Rejected
	if accept {
		status = Accepted
	}
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback()
	cur, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM trade_documents WHERE id = $1 AND deal_id = $2 FOR UPDATE`, id, dealID))
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, err
	}
	if cur.Status != Submitted {
		return Document{}, fmt.Errorf("%w: the document is already %s", ErrState, cur.Status)
	}
	doc, err := scan(tx.QueryRowContext(ctx, `UPDATE trade_documents SET status = $2, decided_by = $3, decided_ms = $4, note = $5
		WHERE id = $1 RETURNING `+cols, id, status, actor, now, note))
	if err != nil {
		return Document{}, err
	}
	if err := event(ctx, tx, id, now, actor, status, note); err != nil {
		return Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, err
	}
	if accept {
		if err := s.Sync(ctx, dealID); err != nil {
			return doc, err
		}
	}
	return doc, nil
}

// confirmable are the escrow statuses in which a custom milestone can be recorded.
var confirmable = []escrow.Status{escrow.StatusFunded, escrow.StatusInTransit, escrow.StatusInInspection, escrow.StatusApproved}

// Sync records every accepted required document the escrow does not have yet as a passed
// milestone (its ref is the document's fingerprint). It does nothing before funding; call it
// again after the buyer funds.
func (s *Service) Sync(ctx context.Context, dealID string) error {
	deal, err := s.Deals.Status(ctx, dealID)
	if err != nil {
		return err
	}
	if !slices.Contains(confirmable, deal.Status) {
		return nil
	}
	docs, err := s.list(ctx, dealID)
	if err != nil {
		return err
	}
	for _, d := range docs {
		if d.Status != Accepted || !slices.Contains(deal.Terms.RequiredMilestones, d.Type) || passed(deal, d.Type) {
			continue
		}
		note := fmt.Sprintf("document %s no. %s accepted by %s", d.Type, d.Number, d.DecidedBy)
		if utf8.RuneCountInString(note) > 240 {
			note = string([]rune(note)[:240])
		}
		if deal, err = s.Deals.ConfirmMilestone(ctx, dealID, escrow.Milestone{Actor: "system:tradedocs", Kind: d.Type, Passed: true,
			Note: note, Ref: "sha256:" + d.SHA256}); err != nil {
			return err
		}
	}
	return nil
}

func passed(d escrow.Deal, kind string) bool {
	for _, m := range d.Milestones {
		if m.Kind == kind && m.Passed {
			return true
		}
	}
	return false
}

func (s *Service) list(ctx context.Context, dealID string) ([]Document, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cols+` FROM trade_documents WHERE deal_id = $1 ORDER BY id DESC LIMIT 200`, dealID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Document{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Checklist returns the deal's document checklist.
func (s *Service) Checklist(ctx context.Context, dealID string) (Checklist, error) {
	deal, err := s.Deals.Status(ctx, dealID)
	if err != nil {
		return Checklist{}, err
	}
	docs, err := s.list(ctx, dealID)
	if err != nil {
		return Checklist{}, err
	}
	reasons := map[string]string{}
	if c := deal.Terms.Corridor; c != nil {
		if reqs, err := Required(Lane{Origin: c.Origin, Destination: c.Destination, Product: c.Product, Category: Category(c.Category), Organic: c.Organic}); err == nil {
			for _, r := range reqs {
				reasons[r.Code] = r.Reason
			}
		}
	}
	cl := Checklist{DealID: deal.ID, Buyer: deal.Buyer, Seller: deal.Seller, EscrowStatus: deal.Status, Corridor: deal.Terms.Corridor,
		Items: []Item{}, Waiting: []string{}, History: docs}
	latest := map[string]*Document{} // newest per type (docs are newest first)
	for i := range docs {
		if _, ok := latest[docs[i].Type]; !ok {
			latest[docs[i].Type] = &docs[i]
		}
	}
	seen := map[string]bool{}
	addItem := func(code string, required bool) {
		dt, ok := Doc(code)
		if !ok || seen[code] {
			return
		}
		seen[code] = true
		it := Item{DocType: dt, Reason: reasons[code], Required: required, Status: Missing, Released: passed(deal, code)}
		if required && it.Reason == "" {
			it.Reason = "Required by the deal's terms"
		}
		if d := latest[code]; d != nil {
			it.Status, it.Document = d.Status, d
		}
		if required && it.Status != Accepted {
			cl.Waiting = append(cl.Waiting, code)
		}
		cl.Items = append(cl.Items, it)
	}
	for _, m := range deal.Terms.RequiredMilestones {
		addItem(m, true)
	}
	for i := len(docs) - 1; i >= 0; i-- { // extra documents, oldest first
		addItem(docs[i].Type, false)
	}
	return cl, nil
}

// ApplyCorridor adds the documents the request's corridor needs to its required milestones (at
// most 10 in all, as package escrow allows) and returns what it added. Call it before creating
// the escrow; a request without a corridor is left as it is.
func ApplyCorridor(req *escrow.CreateRequest) ([]Requirement, error) {
	c := req.Terms.Corridor
	if c == nil {
		return nil, nil
	}
	if c.Category != "" && !ValidCategory(c.Category) {
		return nil, invalid("terms.corridor.category must be one of %s", categoryList())
	}
	reqs, err := Required(Lane{Origin: c.Origin, Destination: c.Destination, Product: c.Product, Category: Category(c.Category), Organic: c.Organic})
	if err != nil {
		return nil, invalid("terms.corridor: %v", err)
	}
	if c.Category == "" {
		c.Category = string(CategoryOf(c.Product))
	}
	var added []Requirement
	for _, r := range reqs {
		if !slices.Contains(req.Terms.RequiredMilestones, r.Code) {
			req.Terms.RequiredMilestones = append(req.Terms.RequiredMilestones, r.Code)
			added = append(added, r)
		}
	}
	if len(req.Terms.RequiredMilestones) > 10 {
		return nil, invalid("the corridor's documents and the deal's own milestones come to more than 10")
	}
	return added, nil
}

func categoryList() string {
	s := make([]string, len(Categories))
	for i, c := range Categories {
		s[i] = string(c)
	}
	return strings.Join(s, ", ")
}
