package escrow

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func pgStore(t *testing.T) *PGStore {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &PGStore{DB: db}
	for i := 0; i < 2; i++ { // idempotent
		if err := s.Init(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestPGLifecycle(t *testing.T) { runLifecycle(t, pgStore(t)) }

func TestPGAuditAppendOnlyAndWebhooks(t *testing.T) {
	ctx := context.Background()
	st := pgStore(t)
	c := newClock()
	secret := []byte(strings.Repeat("w", 40))
	layer := Build(Config{Provider: "sandbox", Fees: DefaultFeePolicy, WebhookSecret: secret}, &Records{Store: st, Now: c.now, Log: quiet()})
	d := must(t)(layer.Provider.CreateEscrow(ctx, deal("pg-1", 1000)))
	if _, err := st.DB.Exec(`UPDATE deal_escrow_events SET body = 'x'`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("audit update allowed: %v", err)
	}
	if _, err := st.DB.Exec(`DELETE FROM deal_escrow_events`); err == nil {
		t.Fatal("audit delete allowed")
	}
	res, err := webhook(t, layer.Webhooks, secret, c.now(), WebhookEvent{ID: "evt_1", Type: WebhookFunded, EscrowID: d.ID})
	if err != nil || res.Outcome != "applied" {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err = webhook(t, layer.Webhooks, secret, c.now(), WebhookEvent{ID: "evt_1", Type: WebhookFunded, EscrowID: d.ID}); err != nil || !res.Duplicate {
		t.Fatalf("replay: %+v %v", res, err)
	}
	if _, err := st.DB.Exec(`DELETE FROM escrow_webhooks`); err == nil {
		t.Fatal("webhook receipt delete allowed")
	}
	if fresh, err := st.RecordWebhook(ctx, WebhookRecord{Provider: "sandbox", EventID: "evt_1", Type: "x", Outcome: "x", BodySHA256: "x"}); err != nil || fresh {
		t.Fatalf("duplicate receipt: %v %v", fresh, err)
	}
	evs, ok, err := st.Events(ctx, d.ID)
	if err != nil || !ok || len(evs) != 2 || evs[1].Source != SourceWebhook {
		t.Fatalf("events: %v %v %+v", ok, err, evs)
	}
	if h, err := st.Heads(ctx); err != nil || len(h) != 1 || h[d.ID] != evs[1].Hash {
		t.Fatalf("heads %v %v", h, err)
	}
}
