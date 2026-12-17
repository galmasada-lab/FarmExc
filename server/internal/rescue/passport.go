package rescue

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/anchor"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Shipment passport: one public document per shipment with its origin, quality inspection,
// weight, journey and customs steps. Anyone holding the passport code (the QR on the paperwork)
// can read it; its SHA-256 is anchored in Bitcoin (package anchor), so a buyer, bank or customs
// officer can check that FarmExc did not change it afterwards.
//
// The passport holds no prices, account names or personal data: the plot polygon is shown only
// as a fingerprint (the buyer, who receives the polygon with the shipment, can match it), and a
// co-operative's member is shown as attributed, not named.

// PassportVersion is bumped when the passport's fields change.
const PassportVersion = 1

// Passport is the public shipment document. Its canonical form is its JSON encoding.
type Passport struct {
	Version    int    `json:"v"`
	ShipmentID string `json:"shipmentId"`
	Simulated  bool   `json:"simulated"`
	Product    string `json:"product"`
	Variety    string `json:"variety,omitempty"`
	Grade      string `json:"grade"`
	Kg         int64  `json:"kg"`
	Origin     struct {
		Place       string `json:"place"`
		Country     string `json:"country"`
		Port        string `json:"port,omitempty"`
		FarmID      string `json:"farmId,omitempty"`
		PlotSHA256  string `json:"plotSha256,omitempty"` // SHA-256 of the plot's JSON points
		PlotPoints  int    `json:"plotPoints,omitempty"`
		CoopMember  bool   `json:"coopMember,omitempty"` // attributed to a co-operative member farmer
		HarvestedOn string `json:"harvestedOn,omitempty"`
		Storage     string `json:"storage"`
	} `json:"origin"`
	Journey struct {
		Carrier      string `json:"carrier"`
		Route        string `json:"route,omitempty"`
		Mode         string `json:"mode,omitempty"`
		Reefer       bool   `json:"reefer"`
		Days         int64  `json:"days,omitempty"`
		State        string `json:"state"`
		TempBreaches int    `json:"tempBreaches"`
	} `json:"journey"`
	Timeline   []PassportStep           `json:"timeline"`
	Customs    []logistics.CustomsEntry `json:"customs"`
	Spec       Spec                     `json:"spec"`
	Inspection *PassportInspection      `json:"inspection,omitempty"`
	Payment    string                   `json:"payment"` // the escrow's state (held, released, ...); simulated
}

// PassportStep is one journey milestone.
type PassportStep struct {
	State string    `json:"state"`
	TS    time.Time `json:"ts"`
	Note  string    `json:"note,omitempty"`
}

// PassportInspection is the arrival inspection as the passport shows it.
type PassportInspection struct {
	Grade        string `json:"grade"`
	DefectBps    int64  `json:"defectBps"`
	Passed       bool   `json:"passed"`
	Reason       string `json:"reason,omitempty"`
	ReportSHA256 string `json:"reportSha256,omitempty"`
	TS           int64  `json:"tsMs"`
}

// SignedPassport is the passport with its canonical body and digest, and the code it is read by.
type SignedPassport struct {
	Code     string   `json:"code,omitempty"`
	Passport Passport `json:"passport"`
	// Body is the exact canonical JSON whose SHA-256 is Digest (and is what gets anchored).
	Body   string `json:"body"`
	Digest string `json:"digest"`
}

// BuildPassport makes the passport of a shipment and its lot.
func BuildPassport(v ShipmentView, lot Lot) Passport {
	var p Passport
	p.Version, p.ShipmentID, p.Simulated = PassportVersion, v.ID, v.Simulated
	p.Product, p.Variety, p.Grade, p.Kg = lot.Product, lot.Variety, lot.Grade, v.Kg
	p.Origin.Place, p.Origin.Country, p.Origin.Port = lot.Location.Name, lot.Location.Country, lot.Location.Port
	p.Origin.Storage = string(lot.Storage)
	if !lot.HarvestedAt.IsZero() {
		p.Origin.HarvestedOn = lot.HarvestedAt.UTC().Format("2006-01-02")
	}
	tr := lot.Trace
	if v.Trace != nil {
		tr = *v.Trace
	}
	p.Origin.FarmID, p.Origin.CoopMember = tr.FarmID, tr.MemberID != ""
	if len(tr.Plot) > 0 {
		b, _ := json.Marshal(tr.Plot)
		h := sha256.Sum256(b)
		p.Origin.PlotSHA256, p.Origin.PlotPoints = hex.EncodeToString(h[:]), len(tr.Plot)
	}
	p.Journey.Carrier, p.Journey.Route, p.Journey.Mode = v.Carrier, v.Quote.Route, string(v.Quote.Mode)
	p.Journey.Reefer, p.Journey.Days, p.Journey.State, p.Journey.TempBreaches = v.Quote.Reefer, v.Quote.Days, v.State, v.TempBreaches
	p.Timeline = []PassportStep{}
	for _, e := range v.Events {
		p.Timeline = append(p.Timeline, PassportStep{State: e.State, TS: e.TS.UTC(), Note: e.Note})
	}
	p.Customs = append([]logistics.CustomsEntry{}, v.Customs...)
	p.Spec = v.Escrow.Spec
	if in := v.Escrow.Inspection; in != nil {
		p.Inspection = &PassportInspection{Grade: in.Grade, DefectBps: in.DefectBps, Passed: in.Passed, Reason: in.Reason,
			ReportSHA256: in.ReportSHA256, TS: in.TSMs}
	}
	p.Payment = v.Escrow.State
	return p
}

// Sign returns the passport's canonical body and SHA-256.
func (p Passport) Sign() SignedPassport {
	b, err := json.Marshal(p)
	if err != nil {
		panic(err) // only plain types
	}
	h := sha256.Sum256(b)
	return SignedPassport{Passport: p, Body: string(b), Digest: hex.EncodeToString(h[:])}
}

var passportCodeRe = regexp.MustCompile(`^[a-z2-7]{26}$`)

// ValidPassportCode reports whether code has the passport code's shape.
func ValidPassportCode(code string) bool { return passportCodeRe.MatchString(code) }

func newPassportCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

func (s *Service) signed(ctx context.Context, v ShipmentView, code string) (SignedPassport, error) {
	lot, err := s.Get(ctx, v.LotID)
	if err != nil {
		return SignedPassport{}, err
	}
	sp := BuildPassport(v, lot.Lot).Sign()
	sp.Code = code
	return sp, nil
}

// IssuePassport returns the shipment's passport and its public code, making the code on first
// use. Only the farmer and the buyer of the shipment may issue it.
func (s *Service) IssuePassport(ctx context.Context, account, id string) (SignedPassport, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SignedPassport{}, err
	}
	defer tx.Rollback()
	v, err := s.lockShipment(ctx, tx, id)
	if err != nil {
		return SignedPassport{}, err
	}
	if v.Farmer != account && v.Buyer != account {
		return SignedPassport{}, ErrNotFound
	}
	var code string
	if err := tx.QueryRowContext(ctx, `SELECT passport FROM rescue_shipments WHERE id = $1`, id).Scan(&code); err != nil {
		return SignedPassport{}, err
	}
	if code == "" {
		if code, err = newPassportCode(); err != nil {
			return SignedPassport{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE rescue_shipments SET passport = $2 WHERE id = $1`, id, code); err != nil {
			return SignedPassport{}, err
		}
		if err := s.event(ctx, tx, account, "passport_issued", v.LotID, struct {
			ID string `json:"id"`
		}{id}); err != nil {
			return SignedPassport{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SignedPassport{}, err
	}
	return s.signed(ctx, v, code)
}

// PassportByCode is the public passport read (the QR code's target).
func (s *Service) PassportByCode(ctx context.Context, code string) (SignedPassport, error) {
	if !ValidPassportCode(code) {
		return SignedPassport{}, ErrNotFound
	}
	v, err := scanShipment(s.DB.QueryRowContext(ctx, `SELECT `+shipCols+` FROM rescue_shipments WHERE passport = $1`, code))
	if errors.Is(err, sql.ErrNoRows) {
		return SignedPassport{}, ErrNotFound
	}
	if err != nil {
		return SignedPassport{}, err
	}
	return s.signed(ctx, v, code)
}

// PassportLeaves lists the current passport digest of every shipment (the anchor source).
func (s *Service) PassportLeaves(ctx context.Context) ([]anchor.Leaf, error) {
	vs, err := s.shipmentsWhere(ctx, `true ORDER BY seq DESC LIMIT 10000`)
	if err != nil {
		return nil, err
	}
	lots := map[string]Lot{}
	out := make([]anchor.Leaf, 0, len(vs))
	for _, v := range vs {
		lot, ok := lots[v.LotID]
		if !ok {
			lv, err := s.Get(ctx, v.LotID)
			if err != nil {
				return nil, fmt.Errorf("lot %s: %w", v.LotID, err)
			}
			lot, lots[v.LotID] = lv.Lot, lv.Lot
		}
		out = append(out, anchor.Leaf{Kind: anchor.KindPassport, Ref: v.ID, Digest: BuildPassport(v, lot).Sign().Digest})
	}
	return out, nil
}

// CustomsInput is one customs step reported by the operator (or, later, a customs connector).
type CustomsInput struct {
	Country   string `json:"country"`
	Direction string `json:"direction"`
	Ref       string `json:"ref"`
	Status    string `json:"status"`
	Note      string `json:"note,omitempty"`
}

// MaxCustomsEntries bounds a shipment's customs steps.
const MaxCustomsEntries = 20

var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// RecordCustoms adds a customs step to a shipment that is booked, in transit or arrived.
func (s *Service) RecordCustoms(ctx context.Context, operator, id string, in CustomsInput) (ShipmentView, error) {
	in.Country, in.Ref, in.Note = strings.ToUpper(strings.TrimSpace(in.Country)), strings.TrimSpace(in.Ref), strings.TrimSpace(in.Note)
	if !countryRe.MatchString(in.Country) {
		return ShipmentView{}, invalid("country: two-letter ISO code, e.g. BD")
	}
	if in.Direction != "export" && in.Direction != "import" {
		return ShipmentView{}, invalid("direction must be export or import")
	}
	if !idRe.MatchString(in.Ref) {
		return ShipmentView{}, invalid("ref: the declaration number, 1–40 letters, digits, . _ / or -")
	}
	if !slices.Contains(logistics.CustomsStatuses, in.Status) {
		return ShipmentView{}, invalid("status must be one of %s", strings.Join(logistics.CustomsStatuses, ", "))
	}
	if err := text("note", in.Note, 200, false); err != nil {
		return ShipmentView{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ShipmentView{}, err
	}
	defer tx.Rollback()
	v, err := s.lockShipment(ctx, tx, id)
	if err != nil {
		return ShipmentView{}, err
	}
	if v.State != logistics.Booked && v.State != logistics.GoodsInTransit && v.State != logistics.Arrived {
		return ShipmentView{}, fmt.Errorf("%w: customs steps are recorded before the inspection (shipment is %s)", ErrState, v.State)
	}
	if len(v.Customs) >= MaxCustomsEntries {
		return ShipmentView{}, invalid("at most %d customs steps per shipment", MaxCustomsEntries)
	}
	e := logistics.CustomsEntry{TS: s.now().UTC().Truncate(time.Millisecond), Country: in.Country, Direction: in.Direction,
		Ref: in.Ref, Status: in.Status, Note: in.Note}
	v.Customs = append(v.Customs, e)
	if err := s.saveShipment(ctx, tx, v); err != nil {
		return ShipmentView{}, err
	}
	if err := s.event(ctx, tx, operator, "shipment_customs", v.LotID, struct {
		ID      string                 `json:"id"`
		Customs logistics.CustomsEntry `json:"customs"`
	}{id, e}); err != nil {
		return ShipmentView{}, err
	}
	return v, tx.Commit()
}
