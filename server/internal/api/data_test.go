package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/consent"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

type fakeConsents struct {
	mu sync.Mutex
	m  map[string]consent.Choices
}

func (f *fakeConsents) Get(_ context.Context, a string) (consent.Choices, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[a], nil
}

func (f *fakeConsents) Set(_ context.Context, a string, c consent.Choices) (consent.Choices, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c.UpdatedMs = 1
	f.m[a] = c
	return c, nil
}

func TestConsentAndFeesAPI(t *testing.T) {
	e, signer := wizardEnv(t, t.TempDir())
	e.ts.Close()
	fc := &fakeConsents{m: map[string]consent.Choices{}}
	fees := ledger.FeeSchedule{TakerCents: 175, MakerCents: 25}
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Consents: fc, Fees: &fees}).Handler())
	ana, _, _ := signer.Issue("ana", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	var c consent.Choices
	r := e.call("GET", "/api/v1/profile/consent", ana, nil)
	json.Unmarshal(r.Data, &c)
	if r.Status != 200 || c.ShareWithBuyers || c.ContactByPartners {
		t.Fatalf("default: %d %+v", r.Status, c)
	}
	if r := e.call("GET", "/api/v1/profile/consent", "", nil); r.Status != 401 {
		t.Fatalf("anonymous: %d", r.Status)
	}
	if r := e.call("PUT", "/api/v1/profile/consent", ana, map[string]any{"shareWithBuyers": true}); r.Status != 400 {
		t.Fatalf("half a choice: %d", r.Status)
	}
	if r := e.call("PUT", "/api/v1/profile/consent", ops, map[string]any{"shareWithBuyers": true, "contactByPartners": true}); r.Status != 403 {
		t.Fatalf("operator: %d", r.Status)
	}
	if r := e.call("PUT", "/api/v1/profile/consent", ana, map[string]any{"shareWithBuyers": true, "contactByPartners": false}); r.Status != 200 {
		t.Fatalf("save: %d %s", r.Status, r.Error)
	}
	if got := fc.m["ana"]; !got.ShareWithBuyers || got.ContactByPartners {
		t.Fatalf("stored %+v", got)
	}

	var fv FeeView
	r = e.call("GET", "/api/v1/fees", "", nil)
	json.Unmarshal(r.Data, &fv)
	if r.Status != 200 || fv.TakerCents != 175 || fv.MakerCents != 25 || fv.MembershipCents != 0 || fv.FarmerFreeYears != 1 || fv.Plan != "free" {
		t.Fatalf("fees: %d %+v", r.Status, fv)
	}
}

// BACKLOG G1: the public rescue feed is an export path; it must never name the seller. Showing who
// sells needs the seller's opt-in (consent.ShareWithBuyers), which no public path uses yet.
func TestRescueFeedNamesNoSeller(t *testing.T) {
	for _, f := range reflect.VisibleFields(reflect.TypeOf(rescue.FeedItem{})) {
		tag := strings.ToLower(f.Tag.Get("json") + " " + f.Name)
		for _, personal := range []string{"owner", "account", "seller", "farmer", "name", "email", "phone"} {
			if strings.Contains(tag, personal) {
				t.Fatalf("public feed field %s carries personal data (%s)", f.Name, personal)
			}
		}
	}
}
