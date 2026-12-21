// Package suppliers builds the public supplier profile a buyer reads before dealing with a seller
// (ARCHITECTURE.md §8b): who the seller is and how far they are verified, whether they passed
// sanctions screening, and their track record on FarmExc: escrowed deals completed, disputed or
// refunded, rescue sales, trade documents accepted the first time, and the certificates buyers
// accepted on their deals.
//
// Privacy: a farmer's own name is shown only when the farmer chose to share their data with
// buyers (the /data/ page); otherwise the profile says "Verified farmer" and the country. Prices,
// buyers' names and document fingerprints are never shown. Sanctions screening appears only as
// "screened, clear"; an open or confirmed match is not published (the operator handles it).
package suppliers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/onboard"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
)

// ErrNotFound: no such supplier, or nothing about it may be shown.
var ErrNotFound = errors.New("supplier not found")

// Screenings is sanctions screening as the profile needs it (package sanctions).
type Screenings interface {
	Latest(ctx context.Context, account string) (sanctions.Screening, bool, error)
}

// Farmers is farmer onboarding as the profile needs it (package onboard).
type Farmers interface {
	Me(ctx context.Context, account string) (onboard.View, error)
}

// Service reads the profile from the ledger database.
type Service struct {
	DB         *sql.DB
	Screenings Screenings // optional
	Farmers    Farmers    // optional
}

// Screening is the public part of the sanctions screening.
type Screening struct {
	Clear     bool     `json:"clear"`
	CheckedMs int64    `json:"checkedMs"`
	Lists     []string `json:"lists"` // un, eu, ofac
}

// Deals is the seller's escrowed-deal record.
type Deals struct {
	Total     int `json:"total"`
	Completed int `json:"completed"` // released or settled
	Open      int `json:"open"`
	Refunded  int `json:"refunded"`
	Cancelled int `json:"cancelled"`
	Disputed  int `json:"disputed"` // deals that had a dispute at any time
}

// Rescue is the seller's No Harvest Wasted record.
type Rescue struct {
	Sales    int `json:"sales"`
	Released int `json:"released"`
	Disputed int `json:"disputed"` // disputed, refunded or settled after a dispute
}

// Documents is the seller's trade-document record.
type Documents struct {
	Submitted int `json:"submitted"`
	Accepted  int `json:"accepted"`
	Rejected  int `json:"rejected"`
	// FirstTimePct is the share of accepted documents that were accepted without an earlier
	// rejection of the same document on the same deal (-1 = none accepted yet).
	FirstTimePct int `json:"firstTimePct"`
}

// Certificate is a certificate a buyer accepted on one of the seller's deals.
type Certificate struct {
	Type       string `json:"type"`
	Issuer     string `json:"issuer"`
	IssuedOn   string `json:"issuedOn"`
	AcceptedMs int64  `json:"acceptedMs"`
}

// Farm is what the farmer shared at onboarding (farmer accounts only).
type Farm struct {
	Village    string   `json:"village,omitempty"`
	Crops      []string `json:"crops,omitempty"`
	FarmHaE1   int64    `json:"farmHaE1,omitempty"`
	Rung       string   `json:"rung"`  // joined | supplier | verified
	Score      int      `json:"score"` // confidence score out of 100
	VouchedBy  string   `json:"vouchedBy,omitempty"`
	PhoneCheck bool     `json:"phoneVerified"`
}

// Profile is the public supplier profile.
type Profile struct {
	Account      string        `json:"account"`
	Name         string        `json:"name"` // "" when the farmer keeps it private
	AccountType  string        `json:"accountType"`
	Country      string        `json:"country"`
	Verified     bool          `json:"verified"` // identity review approved
	VerifiedMs   int64         `json:"verifiedMs,omitempty"`
	MemberSince  int64         `json:"memberSinceMs,omitempty"`
	Screening    *Screening    `json:"screening,omitempty"`
	Farm         *Farm         `json:"farm,omitempty"`
	Deals        Deals         `json:"deals"`
	Rescue       Rescue        `json:"rescue"`
	Documents    Documents     `json:"documents"`
	Certificates []Certificate `json:"certificates"`
	Simulated    bool          `json:"simulated"`
}

var accountRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)

// certificateTypes are the document types that say something lasting about the seller.
var certificateTypes = []string{"organic_certificate", "quality_certificate", "certificate_of_analysis", "halal_certificate"}

// Get returns the account's public profile. An account that is neither an approved identity nor
// an onboarded farmer is not found.
func (s *Service) Get(ctx context.Context, account string) (Profile, error) {
	if !accountRe.MatchString(account) {
		return Profile{}, ErrNotFound
	}
	p := Profile{Account: account, Certificates: []Certificate{}, Documents: Documents{FirstTimePct: -1}, Simulated: true}
	var legal, org, status string
	var decided sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT account_type, legal_name, organisation, country, status, decided_ms,
		(SELECT coalesce(min(ts_ms), 0) FROM kyc_events e WHERE e.account = k.account)
		FROM kyc_profiles k WHERE account = $1`, account).Scan(&p.AccountType, &legal, &org, &p.Country, &status, &decided, &p.MemberSince)
	known := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Profile{}, err
	}
	if known && status == "approved" {
		p.Verified, p.VerifiedMs = true, decided.Int64
	}
	if s.Farmers != nil && strings.HasPrefix(account, "f-") {
		if v, err := s.Farmers.Me(ctx, account); err == nil && v.Farmer.Account != "" {
			f := v.Farmer
			p.Farm = &Farm{Village: f.Village, Crops: f.Crops, FarmHaE1: f.FarmHaE1, Rung: v.Ladder.RungName, Score: v.Ladder.Score,
				VouchedBy: f.VouchedBy, PhoneCheck: f.PhoneVerified}
			if !known {
				p.AccountType, p.Country, p.MemberSince = "farmer", f.Country, f.CreatedMs
				legal, known = f.Name, true
			}
		}
	}
	if !known || status == "rejected" {
		return Profile{}, ErrNotFound
	}
	// Names: organisations are public business names; a farmer's own name only by consent.
	switch {
	case p.AccountType != "farmer":
		p.Name = legal
		if org != "" {
			p.Name = org
		}
	default:
		var share bool
		err := s.DB.QueryRowContext(ctx, `SELECT share_with_buyers FROM data_consents WHERE account = $1`, account).Scan(&share)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Profile{}, err
		}
		if share {
			p.Name = legal
		} else if p.Farm != nil {
			p.Farm.Village = "" // the village with the country would point at the farmer
		}
	}
	if s.Screenings != nil {
		sc, ok, err := s.Screenings.Latest(ctx, account)
		if err != nil {
			return Profile{}, err
		}
		if ok && (sc.Result == sanctions.Clear || sc.Review == sanctions.ReviewFalsePositive) {
			p.Screening = &Screening{Clear: true, CheckedMs: sc.TSMs, Lists: listsOf(sc.Lists)}
		}
	}
	if err := s.deals(ctx, &p); err != nil {
		return Profile{}, err
	}
	return p, nil
}

func listsOf(stamp string) []string {
	out := []string{}
	for _, f := range strings.Fields(stamp) {
		if l, _, ok := strings.Cut(f, ":"); ok {
			out = append(out, l)
		}
	}
	return out
}

func (s *Service) deals(ctx context.Context, p *Profile) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT status, count(*), count(*) FILTER (WHERE coalesce(doc->>'dispute', '') <> '')
		FROM deal_escrows WHERE doc->>'seller' = $1 GROUP BY status`, p.Account)
	if err != nil {
		return fmt.Errorf("supplier deals: %w", err)
	}
	for rows.Next() {
		var st string
		var n, disputed int
		if err := rows.Scan(&st, &n, &disputed); err != nil {
			rows.Close()
			return err
		}
		p.Deals.Total += n
		p.Deals.Disputed += disputed
		switch st {
		case "released", "settled":
			p.Deals.Completed += n
		case "refunded":
			p.Deals.Refunded += n
		case "cancelled":
			p.Deals.Cancelled += n
		default:
			p.Deals.Open += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE escrow_state = 'released'),
		count(*) FILTER (WHERE escrow_state IN ('disputed', 'refunded', 'settled'))
		FROM rescue_shipments WHERE farmer = $1`, p.Account).Scan(&p.Rescue.Sales, &p.Rescue.Released, &p.Rescue.Disputed); err != nil {
		return fmt.Errorf("supplier rescue sales: %w", err)
	}
	var groups, clean int
	if err := s.DB.QueryRowContext(ctx, `WITH d AS (
			SELECT t.deal_id, t.doc_type, t.status FROM trade_documents t JOIN deal_escrows e ON e.id = t.deal_id
			WHERE e.doc->>'seller' = $1)
		SELECT (SELECT count(*) FROM d), (SELECT count(*) FROM d WHERE status = 'accepted'), (SELECT count(*) FROM d WHERE status = 'rejected'),
			(SELECT count(*) FROM (SELECT 1 FROM d GROUP BY deal_id, doc_type HAVING bool_or(status = 'accepted')) a),
			(SELECT count(*) FROM (SELECT 1 FROM d GROUP BY deal_id, doc_type HAVING bool_or(status = 'accepted') AND NOT bool_or(status = 'rejected')) b)`,
		p.Account).Scan(&p.Documents.Submitted, &p.Documents.Accepted, &p.Documents.Rejected, &groups, &clean); err != nil {
		return fmt.Errorf("supplier documents: %w", err)
	}
	if groups > 0 {
		p.Documents.FirstTimePct = clean * 100 / groups
	}
	crow, err := s.DB.QueryContext(ctx, `SELECT t.doc_type, t.issuer, t.issued_on, coalesce(t.decided_ms, 0) FROM trade_documents t
		JOIN deal_escrows e ON e.id = t.deal_id
		WHERE e.doc->>'seller' = $1 AND t.status = 'accepted' AND t.doc_type = ANY($2)
		ORDER BY t.decided_ms DESC LIMIT 10`, p.Account, "{"+strings.Join(certificateTypes, ",")+"}")
	if err != nil {
		return fmt.Errorf("supplier certificates: %w", err)
	}
	defer crow.Close()
	for crow.Next() {
		var c Certificate
		if err := crow.Scan(&c.Type, &c.Issuer, &c.IssuedOn, &c.AcceptedMs); err != nil {
			return err
		}
		p.Certificates = append(p.Certificates, c)
	}
	return crow.Err()
}
