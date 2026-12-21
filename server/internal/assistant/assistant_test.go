package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

type fakePrices struct{}

func (fakePrices) Latest(_ context.Context, f marketintel.Filter, _ int) ([]marketintel.Series, error) {
	if f.Commodity != "maize" || f.Country != "KE" {
		return nil, nil
	}
	return []marketintel.Series{{Source: "wfp", Country: "KE", Market: "Nairobi", Item: "Maize (white)", Stage: "wholesale", Unit: "kg",
		Currency: "KES", Freq: "M", Latest: marketintel.Point{Period: "2026-11-15", Value: 5250},
		Previous: &marketintel.Point{Period: "2026-10-15", Value: 4800}, Attribution: "WFP VAM (CC BY-IGO)"}}, nil
}

func (fakePrices) Commodities(context.Context) ([]marketintel.Commodity, error) {
	return []marketintel.Commodity{{ID: "maize", Series: 3, Latest: "2026-11-15", Sources: 1}}, nil
}

type fakeWeather struct{}

func (fakeWeather) Weather(context.Context, agdata.Coord) (agdata.Report, error) {
	r := int64(125)
	return agdata.Report{Forecast: []agdata.Day{{Date: "2026-12-22", RainDeciMM: &r}},
		Signals: []agdata.Signal{{Kind: "heavy_rain", Severity: "watch", Detail: "Heavy rain 2026-12-22"}}, Attribution: []string{"MET Norway"}}, nil
}

// fakeAPI plays the Messages API: it answers with the queued responses in turn and keeps the
// request bodies.
type fakeAPI struct {
	mu        sync.Mutex
	responses []string
	requests  []map[string]any
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(b, &req)
	f.requests = append(f.requests, req)
	if len(f.responses) == 0 {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"api_error","message":"no more"}}`))
		return
	}
	resp := f.responses[0]
	f.responses = f.responses[1:]
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(resp))
}

func msg(stop, content string, in, out, cacheRead, cacheWrite int) string {
	b, _ := json.Marshal(map[string]any{"id": "msg_x", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
		"content": json.RawMessage(content), "stop_reason": stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": in, "output_tokens": out, "cache_read_input_tokens": cacheRead, "cache_creation_input_tokens": cacheWrite}})
	return string(b)
}

func newSvc(t *testing.T, api http.Handler, cfg Config) *Service {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL
	if cfg.Model == "" {
		cfg.Model = "claude-haiku-5-5"
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	s := New(cfg, db, fakePrices{}, fakeWeather{}, func() time.Time { return now }, nil)
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(context.Background()); err != nil {
		t.Fatal("init must be repeatable:", err)
	}
	return s
}

func TestFromEnv(t *testing.T) {
	env := map[string]string{"FARMEXC_ANTHROPIC_KEY": " k ", "FARMEXC_ASSISTANT_DAILY_USD": "2.5", "FARMEXC_ASSISTANT_PER_FARMER": "7"}
	c := FromEnv(func(k string) string { return env[k] })
	if c.Key != "k" || c.Model != DefaultModel || c.DailyNanoUSD != 2_500_000_000 || c.PerFarmerDay != 7 {
		t.Fatalf("%+v", c)
	}
	if FromEnv(func(string) string { return "" }).Key != "" {
		t.Fatal("no key must mean off")
	}
}

func TestCost(t *testing.T) {
	u := Usage{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheRead: 1_000_000, CacheWrite: 1_000_000}
	if got := u.CostNanoUSD("claude-haiku-5-5"); got != 735_000_000 { // $0.10 + $0.50 + $0.01 + $0.125
		t.Fatal(got)
	}
	if got := (Usage{OutputTokens: 1000}).CostNanoUSD("claude-opus-5-5"); got != 20_000_000 { // $0.02
		t.Fatal(got)
	}
	if (Usage{InputTokens: 1}).CostNanoUSD("some-new-model") < (Usage{InputTokens: 1}).CostNanoUSD("claude-opus-5-5") {
		t.Fatal("unknown models must be charged at least the top rate")
	}
}

func TestOff(t *testing.T) {
	s := New(Config{}, nil, nil, nil, nil, nil)
	if _, err := s.Answer(context.Background(), Question{Account: "f-1", Text: "hi?"}); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
}

func TestAnswerFromOwnPrices(t *testing.T) {
	api := &fakeAPI{responses: []string{
		msg("tool_use", `[{"type":"tool_use","id":"tu_1","name":"official_prices","input":{"product":"maize","country":"KE"}}]`, 50, 40, 0, 1800),
		msg("end_turn", `[{"type":"text","text":"Maize (white) in Nairobi: 52.50 KES/kg wholesale (WFP, 2026-11-15), up from 48.00 in October."}]`, 300, 60, 1800, 0),
	}}
	s := newSvc(t, api, Config{Key: "test-key", DailyNanoUSD: 1e9, PerFarmerDay: 5})
	loc := agdata.Coord{LatE4: -12921, LonE4: 368219}
	got, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Channel: "sms", Lang: "sw", Text: "Bei ya mahindi?", Country: "KE", Crops: []string{"maize"}, Location: &loc})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "52.50") {
		t.Fatal(got)
	}
	if len(api.requests) != 2 {
		t.Fatalf("calls %d", len(api.requests))
	}
	first := api.requests[0]
	if first["model"] != "claude-haiku-5-5" {
		t.Fatal(first["model"])
	}
	sys, _ := json.Marshal(first["system"])
	if !strings.Contains(string(sys), "cache_control") || !strings.Contains(string(sys), "Answer ONLY from the data") {
		t.Fatalf("system: %s", sys)
	}
	user, _ := json.Marshal(first["messages"])
	if !strings.Contains(string(user), "Reply in Kiswahili") || !strings.Contains(string(user), `\u003cquestion\u003eBei ya mahindi?\u003c/question\u003e`) || !strings.Contains(string(user), "country KE") {
		t.Fatalf("intro: %s", user)
	}
	// The tool result the model saw carries our own numbers and the source.
	second, _ := json.Marshal(api.requests[1]["messages"])
	for _, want := range []string{`tool_result`, `52.50`, `48.00`, `WFP VAM`, `wholesale`} {
		if !strings.Contains(string(second), want) {
			t.Fatalf("tool result lacks %s: %s", want, second)
		}
	}
	rep, err := s.Usage(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Days) != 1 || rep.Days[0].Answered != 1 || rep.Days[0].Calls != 2 {
		t.Fatalf("%+v", rep)
	}
	// 350 in x 0.10 + 100 out x 0.50 + 1800 cache read x 0.01 + 1800 cache write x 0.125 per million.
	want := (350*100 + 100*500 + 1800*10 + 1800*125)
	if int64(rep.SpentToday*1e9+0.5) != int64(want) {
		t.Fatalf("spent %v, want %d nano", rep.SpentToday, want)
	}
}

func TestWeatherNeedsLocation(t *testing.T) {
	api := &fakeAPI{responses: []string{
		msg("tool_use", `[{"type":"tool_use","id":"tu_1","name":"weather","input":{}}]`, 50, 20, 0, 0),
		msg("end_turn", `[{"type":"text","text":"Please send your location."}]`, 80, 20, 0, 0),
	}}
	s := newSvc(t, api, Config{Key: "k", DailyNanoUSD: 1e9})
	if _, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Text: "will it rain?"}); err != nil {
		t.Fatal(err)
	}
	second, _ := json.Marshal(api.requests[1]["messages"])
	if !strings.Contains(string(second), "has not shared a location") || !strings.Contains(string(second), `"is_error":true`) {
		t.Fatalf("%s", second)
	}
}

func TestWeatherTool(t *testing.T) {
	s := New(Config{}, nil, fakePrices{}, fakeWeather{}, nil, nil)
	loc := agdata.Coord{}
	out, isErr := s.runTool(context.Background(), Question{Location: &loc}, "weather", `{}`)
	if isErr || !strings.Contains(out, `"rainMm":"12.5"`) || !strings.Contains(out, "heavy_rain") {
		t.Fatal(out)
	}
	if out, isErr := s.runTool(context.Background(), Question{}, "nope", `{}`); !isErr || !strings.Contains(out, "unknown tool") {
		t.Fatal(out)
	}
	if out, _ := s.runTool(context.Background(), Question{}, "official_prices", `{"product":"teff","country":"et"}`); !strings.Contains(out, "no official series") {
		t.Fatal(out)
	}
}

func TestDailyBudget(t *testing.T) {
	api := &fakeAPI{}
	s := newSvc(t, api, Config{Key: "k", DailyNanoUSD: 1000})
	s.record(context.Background(), "f-bbbbbbbbbbbb", "web", Usage{Calls: 1, OutputTokens: 10}, "answered") // 5000 nano
	if _, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Text: "price?"}); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	if len(api.requests) != 0 {
		t.Fatal("must not call the API over budget")
	}
}

func TestFarmerCap(t *testing.T) {
	api := &fakeAPI{responses: []string{msg("end_turn", `[{"type":"text","text":"Hello."}]`, 10, 5, 0, 0)}}
	s := newSvc(t, api, Config{Key: "k", DailyNanoUSD: 1e9, PerFarmerDay: 1})
	q := Question{Account: "f-aaaaaaaaaaaa", Text: "hello there farmexc"}
	if _, err := s.Answer(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Answer(context.Background(), q); !errors.Is(err, ErrFarmerCap) {
		t.Fatal(err)
	}
	if _, err := s.Answer(context.Background(), Question{Account: "f-cccccccccccc", Text: "x?"}); errors.Is(err, ErrFarmerCap) {
		t.Fatal("the cap is per farmer")
	}
}

func TestRefusalAndFailure(t *testing.T) {
	api := &fakeAPI{responses: []string{msg("refusal", `[]`, 10, 0, 0, 0)}}
	s := newSvc(t, api, Config{Key: "k", DailyNanoUSD: 1e9})
	if _, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Text: "x?"}); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	// No responses left: the API answers 500 and the caller falls back.
	if _, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Text: "x?"}); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	var outcomes string
	if err := s.DB.QueryRow(`SELECT string_agg(outcome, ',' ORDER BY id) FROM assistant_usage`).Scan(&outcomes); err != nil {
		t.Fatal(err)
	}
	if outcomes != "refused,error" {
		t.Fatal(outcomes)
	}
}

func TestLoopIsBounded(t *testing.T) {
	tool := msg("tool_use", `[{"type":"tool_use","id":"tu_1","name":"list_products","input":{}}]`, 10, 5, 0, 0)
	api := &fakeAPI{responses: []string{tool, tool, tool, msg("end_turn", `[{"type":"text","text":"Maize has prices."}]`, 10, 5, 0, 0)}}
	s := newSvc(t, api, Config{Key: "k", DailyNanoUSD: 1e9})
	if _, err := s.Answer(context.Background(), Question{Account: "f-aaaaaaaaaaaa", Text: "what products?"}); err != nil {
		t.Fatal(err)
	}
	if len(api.requests) != maxCalls {
		t.Fatalf("calls %d", len(api.requests))
	}
	last, _ := json.Marshal(api.requests[maxCalls-1]["tool_choice"])
	if !strings.Contains(string(last), `"none"`) {
		t.Fatalf("last call must not allow tools: %s", last)
	}
}

func TestClip(t *testing.T) {
	if got := clip(strings.Repeat("א", 1300), maxReply); len([]rune(got)) != maxReply {
		t.Fatal(len([]rune(got)))
	}
}
