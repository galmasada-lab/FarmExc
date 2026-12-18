package onboard

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Channels a farmer can reach FarmExc on.
const (
	ChannelWeb      = "web"
	ChannelSMS      = "sms"
	ChannelWhatsApp = "whatsapp"
)

// Outbound is one message to a farmer.
type Outbound struct {
	To      string // E.164
	Channel string // sms or whatsapp; a sender may fall back to the one it has
	Text    string
}

// Inbound is one message from a farmer, on any channel.
type Inbound struct {
	Channel  string `json:"-"`
	From     string `json:"-"` // E.164; empty on the web, where the session says who it is
	Text     string `json:"text"`
	Lat      string `json:"lat,omitempty"` // a shared location (WhatsApp location message, or the web)
	Lon      string `json:"lon,omitempty"`
	Voice    bool   `json:"-"` // a voice note: transcription is connected at launch
	Lang     string `json:"lang,omitempty"`
	External string `json:"-"` // the provider's message id, for logs
}

// Sender delivers messages. Implementations: LogSender (development), WhatsAppCloud (Meta
// WhatsApp Business Cloud API), AfricasTalking (SMS), and Router to pick by channel.
type Sender interface {
	Send(ctx context.Context, m Outbound) error
}

// LogSender writes messages to the log instead of sending them (never in production: the log
// would hold sign-in codes).
type LogSender struct{ Log *slog.Logger }

// Send implements Sender.
func (l LogSender) Send(_ context.Context, m Outbound) error {
	lg := l.Log
	if lg == nil {
		lg = slog.Default()
	}
	lg.Info("onboard: message (not sent, no provider connected)", "to", MaskPhone(m.To), "channel", m.Channel, "text", m.Text)
	return nil
}

// Router sends on the farmer's channel when that channel is connected, else on SMS.
type Router struct {
	SMS      Sender
	WhatsApp Sender
}

// Send implements Sender.
func (r Router) Send(ctx context.Context, m Outbound) error {
	if m.Channel == ChannelWhatsApp && r.WhatsApp != nil {
		return r.WhatsApp.Send(ctx, m)
	}
	if r.SMS != nil {
		m.Channel = ChannelSMS
		return r.SMS.Send(ctx, m)
	}
	if r.WhatsApp != nil {
		m.Channel = ChannelWhatsApp
		return r.WhatsApp.Send(ctx, m)
	}
	return ErrNoChannel
}

// Config is read from the environment; every provider stays off until its keys are set
// (docs/farmer-onboarding.md, "Connecting the channels").
type Config struct {
	// Demo shows sign-in codes on screen while no SMS provider is connected (simulation only).
	Demo bool
	// WhatsApp Business Cloud API (Meta).
	WAToken, WAPhoneID, WAAppSecret, WAVerifyToken string
	// WANumber is FarmExc's WhatsApp number in E.164, for click-to-chat links (wa.me): the
	// farmer writes first, which proves the number with no code and keeps replies in the
	// free customer-service window.
	WANumber string
	// Africa's Talking SMS.
	ATUser, ATKey, ATFrom string
	// InboundSecret guards the SMS inbound webhook path (/api/v1/farmer/inbound/sms/{secret}).
	InboundSecret string
}

// FromEnv reads the configuration.
func FromEnv(getenv func(string) string) Config {
	return Config{
		Demo:    getenv("FARMEXC_PHONE_DEMO") == "1",
		WAToken: getenv("FARMEXC_WHATSAPP_TOKEN"), WAPhoneID: getenv("FARMEXC_WHATSAPP_PHONE_ID"),
		WAAppSecret: getenv("FARMEXC_WHATSAPP_APP_SECRET"), WAVerifyToken: getenv("FARMEXC_WHATSAPP_VERIFY_TOKEN"),
		WANumber: getenv("FARMEXC_WHATSAPP_NUMBER"),
		ATUser:   getenv("FARMEXC_AT_USERNAME"), ATKey: getenv("FARMEXC_AT_API_KEY"), ATFrom: getenv("FARMEXC_AT_SENDER"),
		InboundSecret: getenv("FARMEXC_SMS_INBOUND_SECRET"),
	}
}

// WhatsAppOn reports whether the WhatsApp channel is fully configured.
func (c Config) WhatsAppOn() bool {
	return c.WAToken != "" && c.WAPhoneID != "" && c.WAAppSecret != "" && c.WAVerifyToken != ""
}

// WhatsAppLink is a click-to-chat link that opens WhatsApp with text typed in ("" when the
// WhatsApp channel or its number is not set).
func (c Config) WhatsAppLink(text string) string {
	n, err := NormalizePhone(c.WANumber)
	if !c.WhatsAppOn() || err != nil {
		return ""
	}
	u := "https://wa.me/" + strings.TrimPrefix(n, "+")
	if text != "" {
		u += "?text=" + url.QueryEscape(text)
	}
	return u
}

// SMSOn reports whether SMS is configured.
func (c Config) SMSOn() bool { return c.ATUser != "" && c.ATKey != "" }

// Sender builds the sender for the configured channels (nil when none is).
func (c Config) Sender(client *http.Client) Sender {
	var r Router
	if c.SMSOn() {
		r.SMS = &AfricasTalking{User: c.ATUser, Key: c.ATKey, From: c.ATFrom, Client: client}
	}
	if c.WhatsAppOn() {
		r.WhatsApp = &WhatsAppCloud{Token: c.WAToken, PhoneID: c.WAPhoneID, Client: client}
	}
	if r.SMS == nil && r.WhatsApp == nil {
		return nil
	}
	return r
}

func client(c *http.Client) *http.Client {
	if c == nil {
		return &http.Client{Timeout: 15 * time.Second}
	}
	return c
}

func post(ctx context.Context, c *http.Client, u, ctype string, body []byte, hdr map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Accept", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := client(c).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s answered %d: %s", req.URL.Host, res.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

// WhatsAppCloud sends text messages with the WhatsApp Business Cloud API. A reply inside the
// 24-hour window after the farmer's last message is a free-form text; starting a conversation
// (welcome after enrollment, sign-in codes) needs a pre-approved template, so those go by SMS.
type WhatsAppCloud struct {
	Token, PhoneID string
	BaseURL        string // default https://graph.facebook.com/v21.0
	Client         *http.Client
}

// Send implements Sender.
func (w *WhatsAppCloud) Send(ctx context.Context, m Outbound) error {
	base := w.BaseURL
	if base == "" {
		base = "https://graph.facebook.com/v21.0"
	}
	body, _ := json.Marshal(map[string]any{
		"messaging_product": "whatsapp", "recipient_type": "individual", "to": strings.TrimPrefix(m.To, "+"),
		"type": "text", "text": map[string]any{"preview_url": false, "body": m.Text},
	})
	return post(ctx, w.Client, base+"/"+url.PathEscape(w.PhoneID)+"/messages", "application/json", body,
		map[string]string{"Authorization": "Bearer " + w.Token})
}

// VerifyWhatsAppSignature checks Meta's X-Hub-Signature-256 header over the raw body.
func VerifyWhatsAppSignature(appSecret string, body []byte, header string) bool {
	sig, ok := strings.CutPrefix(header, "sha256=")
	if !ok || appSecret == "" {
		return false
	}
	want, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(appSecret))
	m.Write(body)
	return hmac.Equal(want, m.Sum(nil))
}

// ParseWhatsApp reads the messages in a WhatsApp Cloud API webhook body. Status updates and
// other events carry no messages and give an empty list.
func ParseWhatsApp(body []byte) ([]Inbound, error) {
	var p struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Messages []struct {
						ID       string                `json:"id"`
						From     string                `json:"from"`
						Type     string                `json:"type"`
						Text     struct{ Body string } `json:"text"`
						Location struct {
							Latitude  json.Number `json:"latitude"`
							Longitude json.Number `json:"longitude"`
						} `json:"location"`
						Button struct{ Text string } `json:"button"`
					} `json:"messages"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&p); err != nil {
		return nil, err
	}
	var out []Inbound
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			for _, m := range c.Value.Messages {
				from, err := NormalizePhone("+" + m.From)
				if err != nil {
					continue
				}
				in := Inbound{Channel: ChannelWhatsApp, From: from, External: m.ID}
				switch m.Type {
				case "text":
					in.Text = m.Text.Body
				case "button":
					in.Text = m.Button.Text
				case "location":
					in.Lat, in.Lon = trimCoord(m.Location.Latitude.String()), trimCoord(m.Location.Longitude.String())
				case "audio", "voice":
					in.Voice = true
				default:
					continue
				}
				out = append(out, in)
			}
		}
	}
	return out, nil
}

// trimCoord keeps four decimals (about 11 m), the grid package agdata reads.
func trimCoord(v string) string {
	if i := strings.IndexByte(v, '.'); i >= 0 && len(v) > i+5 {
		return v[:i+5]
	}
	return v
}

// AfricasTalking sends SMS through Africa's Talking (Kenya, Uganda, Tanzania, Rwanda, Nigeria,
// Ghana and more).
type AfricasTalking struct {
	User, Key, From string
	BaseURL         string // default https://api.africastalking.com/version1/messaging
	Client          *http.Client
}

// Send implements Sender.
func (a *AfricasTalking) Send(ctx context.Context, m Outbound) error {
	base := a.BaseURL
	if base == "" {
		base = "https://api.africastalking.com/version1/messaging"
		if a.User == "sandbox" {
			base = "https://api.sandbox.africastalking.com/version1/messaging"
		}
	}
	f := url.Values{"username": {a.User}, "to": {m.To}, "message": {m.Text}}
	if a.From != "" {
		f.Set("from", a.From)
	}
	return post(ctx, a.Client, base, "application/x-www-form-urlencoded", []byte(f.Encode()), map[string]string{"apiKey": a.Key})
}

// ParseSMS reads an Africa's Talking incoming-message callback (form fields from, text).
func ParseSMS(form url.Values) (Inbound, error) {
	from, err := NormalizePhone(form.Get("from"))
	if err != nil {
		return Inbound{}, err
	}
	text := form.Get("text")
	if text == "" {
		return Inbound{}, errors.New("empty message")
	}
	return Inbound{Channel: ChannelSMS, From: from, Text: text, External: form.Get("id")}, nil
}

// CheckWhatsApp reads the WhatsApp number's details with the configured keys (one live read
// call, nothing is sent) and prints the result. base "" is the Graph API.
func CheckWhatsApp(ctx context.Context, c Config, hc *http.Client, base string, w io.Writer) bool {
	if !c.WhatsAppOn() {
		fmt.Fprintln(w, "WhatsApp: not configured (FARMEXC_WHATSAPP_TOKEN, _PHONE_ID, _APP_SECRET, _VERIFY_TOKEN)")
		return false
	}
	if base == "" {
		base = "https://graph.facebook.com/v21.0"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+url.PathEscape(c.WAPhoneID)+"?fields=display_phone_number,verified_name,quality_rating", nil)
	if err != nil {
		fmt.Fprintln(w, "WhatsApp: FAILED:", err)
		return false
	}
	req.Header.Set("Authorization", "Bearer "+c.WAToken)
	res, err := client(hc).Do(req)
	if err != nil {
		fmt.Fprintln(w, "WhatsApp: FAILED:", err)
		return false
	}
	defer res.Body.Close()
	var body struct {
		Display  string `json:"display_phone_number"`
		Name     string `json:"verified_name"`
		Quality  string `json:"quality_rating"`
		ErrorMsg struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
	if res.StatusCode != http.StatusOK {
		fmt.Fprintf(w, "WhatsApp: FAILED: Meta answered %d: %s\n", res.StatusCode, body.ErrorMsg.Message)
		return false
	}
	fmt.Fprintf(w, "WhatsApp: OK, number %s, name %q, quality %s\n", body.Display, body.Name, body.Quality)
	want, _ := NormalizePhone(c.WANumber)
	got, _ := NormalizePhone("+" + strings.TrimLeft(body.Display, "+"))
	if want != "" && got != "" && want != got {
		fmt.Fprintf(w, "WhatsApp: FAILED: FARMEXC_WHATSAPP_NUMBER is %s but the phone number ID belongs to %s\n", want, got)
		return false
	}
	if want == "" {
		fmt.Fprintln(w, "WhatsApp: note: set FARMEXC_WHATSAPP_NUMBER so the site shows the click-to-chat link")
	}
	return true
}
