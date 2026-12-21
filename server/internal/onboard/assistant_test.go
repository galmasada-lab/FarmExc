package onboard

import (
	"context"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/assistant"
)

type fakeAssistant struct {
	err error
	got []assistant.Question
}

func (f *fakeAssistant) Answer(_ context.Context, q assistant.Question) (string, error) {
	f.got = append(f.got, q)
	if f.err != nil {
		return "", f.err
	}
	return "MODEL ANSWER", nil
}

func TestChatAsksAssistant(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	acct, err := s.ensure(ctx, "+254712000001", "sms", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(ctx, acct, JoinInput{Crop: "potatoes", Lat: "-1.29", Lon: "36.82"}); err != nil {
		t.Fatal(err)
	}
	fa := &fakeAssistant{}
	s.Assistant = fa

	// Commands stay rule-based (and free).
	r, err := s.Chat(ctx, acct, Inbound{Channel: "sms", Text: "PRICE"})
	if err != nil || strings.Contains(r.Text, "MODEL ANSWER") || len(fa.got) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	// A supply report stays rule-based.
	if r, err = s.Chat(ctx, acct, Inbound{Channel: "sms", Text: "I have 20 t of potatoes in March"}); err != nil || len(fa.got) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	// A free question goes to the model, with what we know about the farmer.
	r, err = s.Chat(ctx, acct, Inbound{Channel: "sms", Text: "Should I store my harvest or sell now?", Lang: "en"})
	if err != nil || !strings.Contains(r.Text, "MODEL ANSWER") || len(fa.got) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	q := fa.got[0]
	if q.Account != acct || q.Channel != "sms" || q.Lang != "en" || q.Location == nil || len(q.Crops) == 0 || q.Crops[0] != "potatoes" {
		t.Fatalf("%+v", q)
	}
	// A question naming a crop is answered too.
	if r, err = s.Chat(ctx, acct, Inbound{Channel: "sms", Text: "potatoes price?"}); err != nil || !strings.Contains(r.Text, "MODEL ANSWER") {
		t.Fatalf("%+v %v", r, err)
	}
	// Off, over budget or failing: the rule-based reply stands.
	fa.err = assistant.ErrBudget
	r, err = s.Chat(ctx, acct, Inbound{Channel: "sms", Text: "what about the weather next week?"})
	if err != nil || strings.Contains(r.Text, "MODEL ANSWER") || r.Text == "" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestLooksLikeQuestion(t *testing.T) {
	for in, want := range map[string]bool{"bei?": true, "¿precio": true, "kesho mvua itanyesha": true, "maize": false, "20 t": false} {
		if looksLikeQuestion(in) != want {
			t.Fatal(in)
		}
	}
}
