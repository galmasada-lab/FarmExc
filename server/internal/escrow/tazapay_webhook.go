package escrow

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// TazapaySignatureHeader carries Tazapay's webhook signature: base64(HMAC-SHA256(secret,
// <event id><raw body><created_at>)), with the event's top-level id and created_at
// (developer.tazapay.com, "Webhook Authentication").
const TazapaySignatureHeader = "Signature"

// TazapayWebhookMaxAge is how old a signed event may be. Tazapay retries for up to 24 hours and
// an operator can resend for another day; replays inside the window are caught by the event-id
// deduplication.
const TazapayWebhookMaxAge = 72 * time.Hour

// TazapayWebhooks verifies and translates Tazapay webhooks.
type TazapayWebhooks struct {
	Secret []byte
}

// Provider implements WebhookAdapter.
func (a *TazapayWebhooks) Provider() string { return "tazapay" }

// Configured reports whether the webhook secret is set.
func (a *TazapayWebhooks) Configured() bool { return len(a.Secret) > 0 }

type tazapayEvent struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	CreatedAt string          `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

// TazapaySign returns the Signature header value for body (tests and tooling).
func TazapaySign(secret []byte, eventID string, body []byte, createdAt string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(eventID))
	m.Write(body)
	m.Write([]byte(createdAt))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// Verify implements WebhookAdapter.
func (a *TazapayWebhooks) Verify(h http.Header, body []byte, now time.Time) error {
	if len(a.Secret) == 0 {
		return ErrWebhookOff
	}
	sig := strings.TrimSpace(h.Get(TazapaySignatureHeader))
	var ev tazapayEvent
	if sig == "" || json.Unmarshal(body, &ev) != nil || ev.ID == "" || ev.CreatedAt == "" {
		return ErrSignature
	}
	at, err := time.Parse(time.RFC3339Nano, ev.CreatedAt)
	if err != nil {
		return ErrSignature
	}
	if age := now.Sub(at); age > TazapayWebhookMaxAge || age < -SignatureTolerance {
		return ErrSignature
	}
	if !hmac.Equal([]byte(sig), []byte(TazapaySign(a.Secret, ev.ID, body, ev.CreatedAt))) {
		return ErrSignature
	}
	return nil
}

// tazapayAttention are events the operator must look at: money did not arrive or did not leave.
var tazapayAttention = map[string]bool{
	"payout.failed": true, "payout.reversed": true, "payout.cancelled": true, "payout.requires_action": true,
	"payout.requires_funding": true, "payout.compliance_hold": true, "payout.initiator_bank_hold": true,
	"refund.failed": true, "refund.rejected": true, "refund.cancelled": true, "payment_attempt.reversed": true,
}

// Parse implements WebhookAdapter. checkout.paid funds the escrow and checkout.expired cancels an
// unpaid one. Payouts and refunds are recorded when FarmExc sends them, so their events are
// notices; failures are flagged for the operator.
func (a *TazapayWebhooks) Parse(body []byte) (WebhookEvent, error) {
	var ev tazapayEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.Type == "" {
		return WebhookEvent{}, invalid("webhook body is not a Tazapay event")
	}
	var d struct {
		ID                string          `json:"id"`
		Object            string          `json:"object"`
		Payin             string          `json:"payin"`
		InvoiceCurrency   string          `json:"invoice_currency"`
		AmountPaid        int64           `json:"amount_paid"`
		Status            string          `json:"status"`
		StatusDescription string          `json:"status_description"`
		ReferenceID       string          `json:"reference_id"`
		Metadata          json.RawMessage `json:"metadata"`
	}
	if len(ev.Data) > 0 {
		if err := json.Unmarshal(ev.Data, &d); err != nil {
			return WebhookEvent{}, invalid("webhook data is not a Tazapay object")
		}
	}
	out := WebhookEvent{ID: ev.ID}
	switch {
	case ev.Type == "checkout.paid":
		out.Type, out.ProviderRef, out.AmountMinor, out.Currency = WebhookFunded, d.ID, d.AmountPaid, d.InvoiceCurrency
		out.FundingRef = d.Payin
		if out.FundingRef == "" {
			out.FundingRef = d.ID
		}
		return out, nil
	case ev.Type == "checkout.expired":
		out.Type, out.ProviderRef = WebhookCancelled, d.ID
		out.Note = "checkout expired unpaid at Tazapay"
		return out, nil
	}
	// Notices: find the escrow through our reference (payouts) or the buyer's payment (refunds).
	out.Type = WebhookNotice
	switch {
	case strings.HasPrefix(d.ReferenceID, "esc_"):
		out.EscrowID, _, _ = strings.Cut(d.ReferenceID, ":")
	case metaEscrow(d.Metadata) != "":
		out.EscrowID = metaEscrow(d.Metadata)
	case d.Payin != "":
		out.ProviderRef = d.Payin
	case strings.HasPrefix(d.ID, "chk_"):
		out.ProviderRef = d.ID
	}
	note := ev.Type + " " + d.ID
	if d.StatusDescription != "" {
		note += ": " + d.StatusDescription
	}
	if tazapayAttention[ev.Type] {
		note = "attention: " + note
	}
	out.Note = oneLine(note, 200)
	return out, nil
}

// metaEscrow reads farmexc_escrow from metadata sent as an object or as a JSON string.
func metaEscrow(raw json.RawMessage) string {
	var m map[string]string
	if json.Unmarshal(raw, &m) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil || json.Unmarshal([]byte(s), &m) != nil {
			return ""
		}
	}
	if v := m["farmexc_escrow"]; strings.HasPrefix(v, "esc_") {
		return v
	}
	return ""
}
