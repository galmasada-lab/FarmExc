package kyc

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

func open(t *testing.T) (*Service, *[]map[string]string) {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var pub []map[string]string
	c := &clock{t: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}
	return &Service{DB: l.DB, Now: c.now, OnOwners: func(m map[string]string) { pub = append(pub, m) }}, &pub
}

func TestValidate(t *testing.T) {
	good := Input{AccountType: "farmer", LegalName: "  Dana   Levi ", Country: "IL", Organisation: "", BeneficialOwner: ""}
	in, err := Validate(good)
	if err != nil || in.LegalName != "Dana Levi" || in.BeneficialOwner != "Dana Levi" {
		t.Fatalf("%+v %v", in, err)
	}
	for _, bad := range []Input{
		{AccountType: "bank", LegalName: "Dana Levi", Country: "IL"},
		{AccountType: "farmer", LegalName: "D", Country: "IL"},
		{AccountType: "farmer", LegalName: "<script>", Country: "IL"},
		{AccountType: "farmer", LegalName: "Dana Levi", Country: "il"},
		{AccountType: "farmer", LegalName: "Dana Levi", Country: "XX"},
		{AccountType: "farmer", LegalName: "Dana Levi", Country: "IL", Organisation: "a\nb"},
		{AccountType: "farmer", LegalName: "Dana Levi", Country: "IL", BeneficialOwner: "x"},
	} {
		if _, err := Validate(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted: %v", bad, err)
		}
	}
	if OwnerKey("  ACME   Farms Ltd ") != "acme farms ltd" {
		t.Fatal(OwnerKey("  ACME   Farms Ltd "))
	}
	// Names in any script are allowed.
	if _, err := Validate(Input{AccountType: "trader", LegalName: "דנה לוי", Country: "IL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(Input{AccountType: "broker", LegalName: "José Núñez", Country: "AR", Organisation: "Agro & Co. (S.A.)"}); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycle(t *testing.T) {
	s, pub := open(t)
	ctx := context.Background()
	p, err := s.Get(ctx, "alice")
	if err != nil || p.Status != None || p.Plan != "free" {
		t.Fatalf("%+v %v", p, err)
	}
	in := Input{AccountType: "farmer", LegalName: "Alice Cohen", Country: "IL", Organisation: "Cohen Orchards", BeneficialOwner: "Cohen Family Trust"}
	p, err = s.Submit(ctx, "alice", in)
	if err != nil || p.Status != Submitted || p.SubmittedMs == 0 || p.Plan != "free" || p.BeneficialOwner != "Cohen Family Trust" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := s.Decide(ctx, "ops", "alice", false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rejection without a note: %v", err)
	}
	if _, err := s.Decide(ctx, "ops", "nobody", true, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	p, err = s.Decide(ctx, "ops", "alice", false, "Organisation name does not match the registry")
	if err != nil || p.Status != Rejected || p.DecidedBy != "ops" || p.Note == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := s.Decide(ctx, "ops", "alice", true, ""); !errors.Is(err, ErrState) {
		t.Fatalf("decide twice: %v", err)
	}
	// Resubmitting the same details after a rejection goes back in the queue.
	if p, err = s.Submit(ctx, "alice", in); err != nil || p.Status != Submitted || p.Note != "" || p.DecidedMs != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = s.Decide(ctx, "ops", "alice", true, ""); err != nil || p.Status != Approved {
		t.Fatalf("%+v %v", p, err)
	}
	if last := (*pub)[len(*pub)-1]; last["alice"] != "cohen family trust" {
		t.Fatalf("owners published: %v", *pub)
	}
	n := len(*pub)
	// The same details again change nothing; changed details need a new review and leave the
	// approved set at once.
	if p2, err := s.Submit(ctx, "alice", in); err != nil || p2 != p {
		t.Fatalf("%+v %v", p2, err)
	}
	in.Country = "CY"
	if p, err = s.Submit(ctx, "alice", in); err != nil || p.Status != Submitted {
		t.Fatalf("%+v %v", p, err)
	}
	if len(*pub) != n+1 || len((*pub)[n]) != 0 {
		t.Fatalf("owners after change: %v", *pub)
	}
	q, err := s.Queue(ctx, Submitted)
	if err != nil || len(q) != 1 || q[0].Account != "alice" || q[0].Country != "CY" {
		t.Fatalf("%+v %v", q, err)
	}
	if _, err := s.Queue(ctx, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	var events int
	if err := s.DB.QueryRow(`SELECT count(*) FROM kyc_events WHERE account = 'alice'`).Scan(&events); err != nil || events != 5 {
		t.Fatalf("history rows %d %v", events, err)
	}
	if _, err := s.DB.Exec(`UPDATE kyc_events SET note = 'x'`); err == nil {
		t.Fatal("history is editable")
	}
	if _, err := s.DB.Exec(`DELETE FROM kyc_events`); err == nil {
		t.Fatal("history is deletable")
	}
}

// Randomised: many participants submit and the operator decides at random; the approved owner
// map always equals a model, and the queue lists exactly the submitted profiles in order.
func TestRandomDecisions(t *testing.T) {
	s, pub := open(t)
	ctx := context.Background()
	rng := rand.New(rand.NewSource(11))
	owners := []string{"Acme Farms", "acme  farms", "Galil Co-op", "Negev Dates Ltd"}
	type st struct{ status, owner string }
	model := map[string]st{}
	prev := fmt.Sprint(map[string]string{})
	for i := 0; i < 300; i++ {
		acct := fmt.Sprintf("p%02d", rng.Intn(25))
		if rng.Intn(2) == 0 {
			in := Input{AccountType: Types[rng.Intn(len(Types))], LegalName: "Person " + acct, Country: []string{"IL", "KE", "IN", "BR"}[rng.Intn(4)], BeneficialOwner: owners[rng.Intn(len(owners))]}
			p, err := s.Submit(ctx, acct, in)
			if err != nil {
				t.Fatal(err)
			}
			m := model[acct]
			if !(m.status != "" && m.status != Rejected && p.Status == m.status && OwnerKey(in.BeneficialOwner) == m.owner && p.Country == in.Country) {
				// changed (or first, or after rejection) → submitted; an unchanged one keeps its status
				if p.Status != Submitted && p.Status != m.status {
					t.Fatalf("step %d: %+v after %+v", i, p, m)
				}
			}
			model[acct] = st{p.Status, OwnerKey(in.BeneficialOwner)}
		} else {
			approve := rng.Intn(2) == 0
			_, err := s.Decide(ctx, "ops", acct, approve, "Checked by the desk")
			m, ok := model[acct]
			switch {
			case !ok:
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("step %d: %v", i, err)
				}
			case m.status != Submitted:
				if !errors.Is(err, ErrState) {
					t.Fatalf("step %d: %v", i, err)
				}
			case err != nil:
				t.Fatal(err)
			default:
				m.status = map[bool]string{true: Approved, false: Rejected}[approve]
				model[acct] = m
			}
		}
		got, err := s.Owners(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{}
		for a, m := range model {
			if m.status == Approved {
				want[a] = m.owner
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("step %d: owners %v, want %v", i, got, want)
		}
		// Whenever the approved set changes, surveillance is told the new set.
		if fmt.Sprint(want) != prev {
			if len(*pub) == 0 || fmt.Sprint((*pub)[len(*pub)-1]) != fmt.Sprint(want) {
				t.Fatalf("step %d: surveillance not told the approved owners %v", i, want)
			}
			prev = fmt.Sprint(want)
		}
	}
	q, err := s.Queue(ctx, Submitted)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range model {
		if m.status == Submitted {
			n++
		}
	}
	if len(q) != n {
		t.Fatalf("queue %d, model %d", len(q), n)
	}
	for i := 1; i < len(q); i++ {
		if q[i].SubmittedMs < q[i-1].SubmittedMs {
			t.Fatal("queue not oldest first")
		}
	}
}
