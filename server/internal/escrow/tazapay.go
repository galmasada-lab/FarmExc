package escrow

// Tazapay adapter (owner's choice, 9 Dec 2026). Tazapay is a licensed cross-border payment
// institution (MAS Singapore and others): the buyer pays a Tazapay hosted checkout, the money
// sits in FarmExc's Tazapay balance, and on release Tazapay pays the seller's bank account
// (a Tazapay beneficiary) or refunds the buyer. Built from Tazapay's public v3 API
// (developer.tazapay.com): POST /v3/checkout, GET /v3/checkout/{id}, POST /v3/checkout/{id}/expire,
// POST /v3/payout, POST /v3/refund; HTTP Basic auth (API key:secret); signed webhooks.
//
// Off by default: FromEnv only builds it with FARMEXC_ESCROW_PROVIDER=tazapay and its keys, it
// talks to Tazapay's sandbox unless FARMEXC_ESCROW_TAZAPAY_ENV=production, and production also
// needs FARMEXC_ESCROW_REAL_MONEY_APPROVED=yes (the owner's approval, ARCHITECTURE.md D1).
// Activation steps: docs/tazapay.md.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrProvider is a failure reported by (or reaching) the payment provider. Nothing was recorded.
var ErrProvider = errors.New("payment provider error")

// Tazapay base URLs.
const (
	TazapaySandboxURL    = "https://service-sandbox.tazapay.com"
	TazapayProductionURL = "https://service.tazapay.com"
)

// TazapayConfig is the adapter's settings (FARMEXC_ESCROW_TAZAPAY_*).
type TazapayConfig struct {
	Env           string // sandbox (default) | production
	BaseURL       string // from Env; tests point it at a fake server
	APIKey        string
	APISecret     string
	WebhookSecret []byte // the dashboard's webhook "secret token"
	// PayoutPurpose is Tazapay's payout purpose code (PYR001-PYR036) used for sellers' payouts.
	PayoutPurpose string
	// ReturnURL is where the hosted checkout sends the buyer back (success and cancel).
	ReturnURL string
	// Parties maps FarmExc accounts to Tazapay buyer details and seller beneficiaries.
	Parties Parties
}

// Parties resolves FarmExc accounts to what Tazapay needs. Errors should wrap ErrInvalid.
type Parties interface {
	// Buyer returns the paying company's details for the hosted checkout.
	Buyer(ctx context.Context, account string) (TazapayCustomer, error)
	// SellerBeneficiary returns the seller's Tazapay beneficiary id (bnf_...), created and
	// verified at Tazapay when the seller was onboarded.
	SellerBeneficiary(ctx context.Context, account string) (string, error)
}

// TazapayCustomer is a buyer as Tazapay's checkout needs it.
type TazapayCustomer struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"` // ISO 3166-1 alpha-2
}

// PartyDirectory is a Parties read from a JSON file (FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE):
// {"buyers": {"<account>": {"name", "email", "country"}}, "sellers": {"<account>": "bnf_..."}}.
// It is enough for a pilot with a few onboarded companies; a database table replaces it later.
type PartyDirectory struct {
	Buyers  map[string]TazapayCustomer `json:"buyers"`
	Sellers map[string]string          `json:"sellers"`
}

var (
	countryRe     = regexp.MustCompile(`^[A-Z]{2}$`)
	beneficiaryRe = regexp.MustCompile(`^bnf_[A-Za-z0-9]{4,64}$`)
	purposeRe     = regexp.MustCompile(`^PYR0[0-3][0-9]$`)
)

// LoadPartyDirectory reads and checks a party file.
func LoadPartyDirectory(path string) (*PartyDirectory, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p PartyDirectory
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("parties file: %w", err)
	}
	for acct, c := range p.Buyers {
		if !partyRe.MatchString(acct) || strings.TrimSpace(c.Name) == "" || !strings.Contains(c.Email, "@") || !countryRe.MatchString(c.Country) {
			return nil, fmt.Errorf("parties file: buyer %q needs an account name, name, email and 2-letter country", acct)
		}
	}
	for acct, b := range p.Sellers {
		if !partyRe.MatchString(acct) || !beneficiaryRe.MatchString(b) {
			return nil, fmt.Errorf("parties file: seller %q needs a Tazapay beneficiary id (bnf_...)", acct)
		}
	}
	return &p, nil
}

// Buyer implements Parties.
func (p *PartyDirectory) Buyer(_ context.Context, account string) (TazapayCustomer, error) {
	if c, ok := p.Buyers[account]; ok {
		return c, nil
	}
	return TazapayCustomer{}, invalid("buyer %s is not onboarded with Tazapay yet", account)
}

// SellerBeneficiary implements Parties.
func (p *PartyDirectory) SellerBeneficiary(_ context.Context, account string) (string, error) {
	if b, ok := p.Sellers[account]; ok {
		return b, nil
	}
	return "", invalid("seller %s has no Tazapay payout account yet", account)
}

func tazapayFromEnv(get func(string) string) (*TazapayConfig, error) {
	c := &TazapayConfig{Env: "sandbox", APIKey: get("FARMEXC_ESCROW_TAZAPAY_API_KEY"), APISecret: get("FARMEXC_ESCROW_TAZAPAY_API_SECRET"),
		WebhookSecret: []byte(get("FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET")), PayoutPurpose: get("FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE"),
		ReturnURL: "https://farmexc.com/deals"}
	if c.APIKey == "" || c.APISecret == "" {
		return nil, errors.New("FARMEXC_ESCROW_PROVIDER=tazapay needs FARMEXC_ESCROW_TAZAPAY_API_KEY and FARMEXC_ESCROW_TAZAPAY_API_SECRET (docs/tazapay.md)")
	}
	if len(c.WebhookSecret) < 16 {
		return nil, errors.New("FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET must be the webhook secret token from the Tazapay dashboard (docs/tazapay.md)")
	}
	if !purposeRe.MatchString(c.PayoutPurpose) {
		return nil, errors.New("FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE must be a Tazapay purpose code PYR001-PYR036 (ask Tazapay which fits goods payments)")
	}
	if v := get("FARMEXC_ESCROW_TAZAPAY_RETURN_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, errors.New("FARMEXC_ESCROW_TAZAPAY_RETURN_URL must be an https URL")
		}
		c.ReturnURL = v
	}
	switch env := get("FARMEXC_ESCROW_TAZAPAY_ENV"); env {
	case "", "sandbox":
		c.BaseURL = TazapaySandboxURL
	case "production":
		if get("FARMEXC_ESCROW_REAL_MONEY_APPROVED") != "yes" {
			return nil, errors.New("FARMEXC_ESCROW_TAZAPAY_ENV=production moves real money: it needs FARMEXC_ESCROW_REAL_MONEY_APPROVED=yes, set only after the owner's approval (ARCHITECTURE.md D1)")
		}
		c.Env, c.BaseURL = "production", TazapayProductionURL
	default:
		return nil, errors.New("FARMEXC_ESCROW_TAZAPAY_ENV must be sandbox or production")
	}
	c.Parties = &PartyDirectory{}
	if path := get("FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE"); path != "" {
		p, err := LoadPartyDirectory(path)
		if err != nil {
			return nil, err
		}
		c.Parties = p
	}
	return c, nil
}

// tazapayClient calls Tazapay's v3 API.
type tazapayClient struct {
	base, key, secret string
	http              *http.Client
}

// tazapayAPIError keeps Tazapay's message, without secrets, for logs and the operator.
type tazapayAPIError struct {
	status  int
	message string
}

func (e *tazapayAPIError) Error() string {
	return fmt.Sprintf("tazapay: HTTP %d: %s", e.status, e.message)
}

func (e *tazapayAPIError) Unwrap() error { return ErrProvider }

func (c *tazapayClient) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.key, c.secret)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: tazapay unreachable: %v", ErrProvider, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: tazapay response: %v", ErrProvider, err)
	}
	var env struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode > 299 || env.Status == "error" {
		msg := env.Message
		for _, e := range env.Errors {
			msg += "; " + e.Message
		}
		return &tazapayAPIError{status: resp.StatusCode, message: oneLine(msg, 300)}
	}
	if out != nil {
		if len(env.Data) == 0 {
			return fmt.Errorf("%w: tazapay response without data", ErrProvider)
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("%w: tazapay response: %v", ErrProvider, err)
		}
	}
	return nil
}

func oneLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	if s == "" {
		s = "no message"
	}
	return s
}

func metadata(kv map[string]string) string {
	b, _ := json.Marshal(kv)
	return string(b)
}

// Tazapay is the Tazapay escrow provider. Escrows opened before it was switched on stay with the
// sandbox and are handled by it.
type Tazapay struct {
	R       *Records
	C       TazapayConfig
	client  *tazapayClient
	sandbox *Sandbox
}

// NewTazapay returns the provider; hc nil = a client with a 30 s timeout.
func NewTazapay(r *Records, c TazapayConfig, hc *http.Client) *Tazapay {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	if c.Parties == nil {
		c.Parties = &PartyDirectory{}
	}
	return &Tazapay{R: r, C: c, sandbox: NewSandbox(r),
		client: &tazapayClient{base: strings.TrimRight(c.BaseURL, "/"), key: c.APIKey, secret: c.APISecret, http: hc}}
}

// Name implements Provider.
func (t *Tazapay) Name() string { return "tazapay" }

// Live implements Provider: real money moves only against Tazapay's production API.
func (t *Tazapay) Live() bool { return t.C.Env == "production" }

type tazapayCheckout struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	Status          string `json:"status"`
	PaymentStatus   string `json:"payment_status"`
	AmountPaid      int64  `json:"amount_paid"`
	InvoiceCurrency string `json:"invoice_currency"`
	Payin           string `json:"payin"`
}

// CreateEscrow implements Provider: a hosted checkout for what the buyer pays (goods plus any
// fees on the buyer), then the escrow record with the checkout id and payment link.
func (t *Tazapay) CreateEscrow(ctx context.Context, req CreateRequest) (Deal, error) {
	if err := req.normalize(); err != nil {
		return Deal{}, err
	}
	if req.Actor == "" {
		return Deal{}, invalid("actor is required")
	}
	if ex, err := t.R.Existing(ctx, t.Name(), req); err == nil || !errors.Is(err, ErrNotFound) {
		return ex, err
	}
	split, err := t.R.Quote(req.AmountMinor, req.Reference.Kind, req.ExtraFees)
	if err != nil {
		return Deal{}, err
	}
	if split.BuyerPaysMinor > math.MaxInt32 {
		return Deal{}, invalid("a Tazapay checkout takes at most %d minor units; split the deal", int64(math.MaxInt32))
	}
	cust, err := t.C.Parties.Buyer(ctx, req.Buyer)
	if err != nil {
		return Deal{}, err
	}
	// Collect only what can be paid out: the seller must already have a payout account.
	if _, err := t.C.Parties.SellerBeneficiary(ctx, req.Seller); err != nil {
		return Deal{}, err
	}
	desc := "FarmExc deal " + req.Reference.DealID
	body := map[string]any{
		"amount":           split.BuyerPaysMinor,
		"invoice_currency": req.Currency,
		"customer_details": map[string]string{"name": cust.Name, "email": cust.Email, "country": cust.Country},
		"success_url":      t.C.ReturnURL, "cancel_url": t.C.ReturnURL,
		"transaction_description": desc,
		"reference_id":            "farmexc:" + req.Reference.Kind + ":" + req.Reference.DealID,
		"customer_fee_percentage": 0,
		"expires_at":              t.R.now().UTC().Add(time.Duration(req.Terms.FundingHours) * time.Hour).Format(time.RFC3339),
		"items":                   []map[string]any{{"name": desc, "quantity": 1, "amount": split.BuyerPaysMinor}},
		"metadata":                metadata(map[string]string{"farmexc_kind": req.Reference.Kind, "farmexc_deal": req.Reference.DealID}),
	}
	var co tazapayCheckout
	if err := t.client.do(ctx, http.MethodPost, "/v3/checkout", body, &co); err != nil {
		return Deal{}, err
	}
	d, err := t.R.OpenExternal(ctx, t.Name(), co.ID, co.URL, req)
	if err != nil {
		// Do not leave a payable checkout without an escrow behind it.
		if xerr := t.client.do(ctx, http.MethodPost, "/v3/checkout/"+url.PathEscape(co.ID)+"/expire", nil, nil); xerr != nil {
			t.R.log().Error("tazapay checkout left open", "checkout", co.ID, "err", xerr)
		}
		return Deal{}, err
	}
	return d, nil
}

// own returns the escrow and whether Tazapay holds it (false: a sandbox escrow).
func (t *Tazapay) own(ctx context.Context, id string) (Deal, bool, error) {
	d, err := t.R.Store.Get(ctx, id)
	if err != nil {
		return d, false, err
	}
	return d, d.Provider == t.Name(), nil
}

// MarkFunded implements Provider: an operator's manual check; the funded webhook normally does
// it. Tazapay must report the checkout as paid in full.
func (t *Tazapay) MarkFunded(ctx context.Context, id string, f Funding) (Deal, error) {
	d, mine, err := t.own(ctx, id)
	if err != nil || !mine {
		if err != nil {
			return Deal{}, err
		}
		return t.sandbox.MarkFunded(ctx, id, f)
	}
	if d.Status != StatusPendingFunding {
		return Deal{}, stateErr(&d, ActFund)
	}
	var co tazapayCheckout
	if err := t.client.do(ctx, http.MethodGet, "/v3/checkout/"+url.PathEscape(d.ProviderRef), nil, &co); err != nil {
		return Deal{}, err
	}
	if co.PaymentStatus != "paid" {
		return Deal{}, invalid("Tazapay reports the checkout as %q, not paid", oneLine(co.PaymentStatus, 40))
	}
	ref := co.Payin
	if ref == "" {
		ref = co.ID
	}
	return t.R.Apply(ctx, id, Action{Type: ActFund, Actor: f.Actor, FundingRef: ref, AmountMinor: co.AmountPaid, Currency: co.InvoiceCurrency})
}

// ConfirmMilestone implements Provider. Milestones are FarmExc's records; Tazapay is not called.
func (t *Tazapay) ConfirmMilestone(ctx context.Context, id string, m Milestone) (Deal, error) {
	return t.sandbox.ConfirmMilestone(ctx, id, m)
}

// OpenDispute implements Provider: the escrow is frozen in FarmExc; the money stays in the
// Tazapay balance until the operator resolves it.
func (t *Tazapay) OpenDispute(ctx context.Context, id, actor, reason string) (Deal, error) {
	return t.sandbox.OpenDispute(ctx, id, actor, reason)
}

// PartialRelease implements Provider.
func (t *Tazapay) PartialRelease(ctx context.Context, id, actor string, goodsMinor int64, note string) (Deal, error) {
	return t.move(ctx, id, Action{Type: ActPartialRelease, Actor: actor, AmountMinor: goodsMinor, Note: note},
		func() (Deal, error) { return t.sandbox.PartialRelease(ctx, id, actor, goodsMinor, note) })
}

// Release implements Provider.
func (t *Tazapay) Release(ctx context.Context, id, actor, note string) (Deal, error) {
	return t.move(ctx, id, Action{Type: ActRelease, Actor: actor, Note: note},
		func() (Deal, error) { return t.sandbox.Release(ctx, id, actor, note) })
}

// Refund implements Provider.
func (t *Tazapay) Refund(ctx context.Context, id, actor, reason string) (Deal, error) {
	return t.move(ctx, id, Action{Type: ActRefund, Actor: actor, Note: reason},
		func() (Deal, error) { return t.sandbox.Refund(ctx, id, actor, reason) })
}

// ResolveDispute implements Provider.
func (t *Tazapay) ResolveDispute(ctx context.Context, id, actor string, r Resolution) (Deal, error) {
	return t.move(ctx, id, Action{Type: ActResolve, Actor: actor, Outcome: r.Outcome, AmountMinor: r.SellerMinor, Note: r.Note},
		func() (Deal, error) { return t.sandbox.ResolveDispute(ctx, id, actor, r) })
}

// Cancel implements Provider: the unpaid checkout is expired at Tazapay first.
func (t *Tazapay) Cancel(ctx context.Context, id, actor, reason string) (Deal, error) {
	_, mine, err := t.own(ctx, id)
	if err != nil {
		return Deal{}, err
	}
	if !mine {
		return t.sandbox.Cancel(ctx, id, actor, reason)
	}
	return t.R.ApplyWith(ctx, id, Action{Type: ActCancel, Actor: actor, Note: reason}, func(after *Deal, _ int) error {
		return t.client.do(ctx, http.MethodPost, "/v3/checkout/"+url.PathEscape(after.ProviderRef)+"/expire", nil, nil)
	})
}

// Status implements Provider.
func (t *Tazapay) Status(ctx context.Context, id string) (Deal, error) {
	return t.R.Store.Get(ctx, id)
}

// move applies a money-moving action: each new payout is sent to Tazapay (a payout to the
// seller's beneficiary, or a refund of the buyer's payment) before the escrow is saved.
func (t *Tazapay) move(ctx context.Context, id string, a Action, sandbox func() (Deal, error)) (Deal, error) {
	_, mine, err := t.own(ctx, id)
	if err != nil {
		return Deal{}, err
	}
	if !mine {
		return sandbox()
	}
	return t.R.ApplyWith(ctx, id, a, func(after *Deal, first int) error {
		var sent []string
		for i := first; i < len(after.Payouts); i++ {
			p := &after.Payouts[i]
			var err error
			switch {
			case p.Kind == PayoutRelease && p.ToSellerMinor > 0:
				p.ProviderRef, err = t.payout(ctx, after, i, p.ToSellerMinor)
			case p.Kind == PayoutRefund && p.ToBuyerMinor > 0:
				p.ProviderRef, err = t.refund(ctx, after, p.ToBuyerMinor, a.Note)
			}
			if err != nil {
				if len(sent) > 0 {
					// Part of the money already moved: nothing is recorded, so the operator must
					// reconcile at Tazapay before retrying.
					t.R.log().Error("tazapay partial movement; reconcile before retrying", "escrow", after.ID, "sent", strings.Join(sent, ","), "err", err)
					return fmt.Errorf("%w (already sent at Tazapay: %s; reconcile before retrying)", err, strings.Join(sent, ", "))
				}
				return err
			}
			if p.ProviderRef != "" {
				sent = append(sent, p.ProviderRef)
			}
		}
		return nil
	})
}

func (t *Tazapay) payout(ctx context.Context, d *Deal, idx int, amount int64) (string, error) {
	bnf, err := t.C.Parties.SellerBeneficiary(ctx, d.Seller)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"beneficiary": bnf, "amount": amount, "currency": d.Currency, "holding_currency": d.Currency,
		"purpose": t.C.PayoutPurpose, "transaction_description": "FarmExc deal " + d.Reference.DealID,
		"reference_id": d.ID + ":" + strconv.Itoa(idx),
		"metadata":     metadata(map[string]string{"farmexc_escrow": d.ID}),
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := t.client.do(ctx, http.MethodPost, "/v3/payout", body, &out); err != nil {
		return "", err
	}
	if out.ID == "" || out.Status == "failed" || out.Status == "cancelled" {
		return "", fmt.Errorf("%w: tazapay payout %s %s", ErrProvider, oneLine(out.ID, 64), oneLine(out.Status, 32))
	}
	return out.ID, nil
}

func (t *Tazapay) refund(ctx context.Context, d *Deal, amount int64, reason string) (string, error) {
	if reason == "" {
		reason = "FarmExc escrow refund"
	}
	body := map[string]any{
		"payin": d.ProviderRef, "amount": amount, "currency": d.Currency, "reason": reason,
		"metadata": metadata(map[string]string{"farmexc_escrow": d.ID}),
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := t.client.do(ctx, http.MethodPost, "/v3/refund", body, &out); err != nil {
		return "", err
	}
	if out.ID == "" || out.Status == "failed" || out.Status == "rejected" {
		return "", fmt.Errorf("%w: tazapay refund %s %s", ErrProvider, oneLine(out.ID, 64), oneLine(out.Status, 32))
	}
	return out.ID, nil
}
