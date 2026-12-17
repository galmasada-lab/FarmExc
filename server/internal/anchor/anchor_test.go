package anchor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func digest(s string) string { d := sha256.Sum256([]byte(s)); return hex.EncodeToString(d[:]) }

func TestMerkle(t *testing.T) {
	for n := 1; n <= 9; n++ {
		var hs [][32]byte
		for i := 0; i < n; i++ {
			hs = append(hs, Leaf{Kind: KindPassport, Ref: string(rune('a' + i)), Digest: digest(string(rune('a' + i)))}.Hash())
		}
		want, _ := Tree(hs, -1)
		for i := range hs {
			root, path := Tree(hs, i)
			if root != want {
				t.Fatalf("n=%d i=%d root differs", n, i)
			}
			got, err := Climb(hs[i], path)
			if err != nil || got != want {
				t.Fatalf("n=%d i=%d path does not climb to the root", n, i)
			}
			if n > 1 {
				bad := append([]Step(nil), path...)
				bad[0].Hash = strings.Repeat("0", 64)
				if got, _ := Climb(hs[i], bad); got == want {
					t.Fatalf("n=%d i=%d a changed sibling still verifies", n, i)
				}
			}
		}
	}
	// Known vector, also checked by web/lib/proof.test.ts.
	l := Leaf{Kind: "passport", Ref: "shp-1", Digest: digest("x")}
	h := l.Hash()
	if hex.EncodeToString(h[:]) != leafVector {
		t.Fatalf("leaf hash %x", h)
	}
	if (Leaf{Kind: "x", Ref: "y", Digest: "ABC"}).valid() == nil {
		t.Fatal("bad digest accepted")
	}
}

const leafVector = "eec7f51f9c4b8ba155587884ff7ad45665918d4d9e2e7107683f8585338b8a79"

// TestPythonInterop parses a proof written by the reference implementation (testdata/python.ots,
// made with python-opentimestamps: two calendars, one upgraded to Bitcoin block 358391) and
// writes it back byte for byte.
func TestPythonInterop(t *testing.T) {
	b, err := os.ReadFile("testdata/python.ots")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, FileMagic) || b[len(FileMagic)] != 1 || b[len(FileMagic)+1] != opSHA256 {
		t.Fatal("header")
	}
	var root [32]byte
	copy(root[:], b[len(FileMagic)+2:len(FileMagic)+34])
	if hex.EncodeToString(root[:]) != digest("farmexc") {
		t.Fatalf("digest %x", root)
	}
	ts, err := ParseTimestamp(b[len(FileMagic)+34:])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(File(root, ts), b) {
		t.Fatal("re-serialized proof differs from the reference implementation's")
	}
	if hs := ts.BitcoinHeights(); len(hs) != 1 || hs[0] != 358391 {
		t.Fatalf("heights %v", hs)
	}
	ps := ts.Pendings(root[:])
	if len(ps) != 2 {
		t.Fatalf("pendings %+v", ps)
	}
	m := sha256.Sum256(append(root[:], bytes.Repeat([]byte{1}, 16)...))
	m = sha256.Sum256(append(bytes.Repeat([]byte{2}, 4), m[:]...))
	for _, p := range ps {
		if p.URI == "https://a.example" && !bytes.Equal(p.Commitment, m[:]) {
			t.Fatalf("commitment %x", p.Commitment)
		}
	}
	if _, err := ParseTimestamp(b[len(FileMagic)+34 : len(b)-3]); err == nil {
		t.Fatal("truncated proof parsed")
	}
}

// fakeCalendar speaks the calendar protocol: POST /digest answers append(nonce), sha256, pending;
// GET /timestamp/<commitment> answers sha256 + a Bitcoin attestation once confirmed.
type fakeCalendar struct {
	mu        sync.Mutex
	srv       *httptest.Server
	confirmed bool
	commits   map[string]bool
	posts     int
}

func newFakeCalendar(t *testing.T) *fakeCalendar {
	f := &fakeCalendar{commits: map[string]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/digest":
			d, _ := io.ReadAll(r.Body)
			nonce := bytes.Repeat([]byte{byte(f.posts + 1)}, 16)
			f.posts++
			c := sha256.Sum256(append(d, nonce...))
			f.commits[hex.EncodeToString(c[:])] = true
			var p bytes.Buffer
			writeVarBytes(&p, []byte(f.srv.URL))
			ts := &Timestamp{Edges: []Edge{{Op: Op{Tag: opAppend, Arg: nonce}, Child: &Timestamp{Edges: []Edge{{Op: Op{Tag: opSHA256},
				Child: &Timestamp{Attestations: []Attestation{{Tag: tagPending, Payload: p.Bytes()}}}}}}}}}
			w.Write(ts.Bytes())
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/timestamp/"):
			if !f.confirmed || !f.commits[strings.TrimPrefix(r.URL.Path, "/timestamp/")] {
				http.NotFound(w, r)
				return
			}
			var p bytes.Buffer
			writeVarUint(&p, 900123)
			ts := &Timestamp{Edges: []Edge{{Op: Op{Tag: opSHA256}, Child: &Timestamp{Attestations: []Attestation{{Tag: tagBitcoin, Payload: p.Bytes()}}}}}}
			w.Write(ts.Bytes())
		default:
			http.Error(w, "no", http.StatusBadRequest)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestServiceAnchorsAndProves(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	cal1, cal2 := newFakeCalendar(t), newFakeCalendar(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	leaves := []Leaf{
		{Kind: KindEscrow, Ref: "esc-1", Digest: digest("e1")},
		{Kind: KindPassport, Ref: "shp-1", Digest: digest("p1")},
		{Kind: KindPassport, Ref: "shp-2", Digest: digest("p2")},
		{Kind: KindPassport, Ref: "bad", Digest: "nothex"},
	}
	s := &Service{DB: db, Now: func() time.Time { return now },
		Stamper: &Calendars{URLs: []string{cal1.srv.URL, cal2.srv.URL, "http://127.0.0.1:1"}},
		Sources: []Source{func(context.Context) ([]Leaf, error) { return leaves, nil }}}
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx); err != nil {
		t.Fatal("init twice:", err)
	}
	if _, err := s.Proof(ctx, KindPassport, "shp-1"); err != ErrNotFound {
		t.Fatal("proof before anchoring")
	}
	b, err := s.RunOnce(ctx)
	if err != nil || b == nil || b.Leaves != 3 || len(b.Calendars) != 2 || b.Status != "pending" {
		t.Fatalf("%+v %v", b, err)
	}
	if b2, err := s.RunOnce(ctx); err != nil || b2 != nil {
		t.Fatalf("nothing new must make no batch: %+v %v", b2, err)
	}
	p, err := s.Proof(ctx, KindPassport, "shp-1")
	if err != nil {
		t.Fatal(err)
	}
	lh := p.Leaf.Hash()
	root, err := Climb(lh, p.Path)
	if err != nil || hex.EncodeToString(root[:]) != p.Batch.Root {
		t.Fatal("proof path does not reach the root")
	}
	if !bytes.HasPrefix(p.OTS, FileMagic) || !bytes.Equal(p.OTS[len(FileMagic)+2:len(FileMagic)+34], root[:]) {
		t.Fatal(".ots file is not for the root")
	}
	ts, _ := ParseTimestamp(p.OTS[len(FileMagic)+34:])
	if len(ts.Pendings(root[:])) != 2 {
		t.Fatal("both calendars' promises in the proof")
	}

	// A passport changes: only its new digest is anchored, in a new batch.
	leaves[1].Digest = digest("p1-arrived")
	b3, err := s.RunOnce(ctx)
	if err != nil || b3 == nil || b3.Leaves != 1 {
		t.Fatalf("%+v %v", b3, err)
	}
	if p, _ := s.Proof(ctx, KindPassport, "shp-1"); p.Leaf.Digest != leaves[1].Digest || p.Batch.ID != b3.ID || len(p.Path) != 0 {
		t.Fatalf("latest proof %+v", p)
	}

	// Bitcoin confirms; upgrade runs at most hourly per batch.
	cal1.confirmed, cal2.confirmed = true, true
	now = now.Add(2 * time.Hour)
	if _, err := s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.Status(ctx)
	if err != nil || st.Confirmed != 2 || st.Pending != 0 || st.Anchored != 4 || !st.Enabled || st.Batches[0].BitcoinHeight != 900123 {
		t.Fatalf("%+v %v", st, err)
	}
	p, _ = s.Proof(ctx, KindEscrow, "esc-1")
	ts, _ = ParseTimestamp(p.OTS[len(FileMagic)+34:])
	if hs := ts.BitcoinHeights(); len(hs) == 0 || p.Batch.Status != "confirmed" {
		t.Fatalf("upgraded proof heights %v %+v", hs, p.Batch)
	}
	if _, err := db.Exec(`DELETE FROM anchor_leaves`); err == nil {
		t.Fatal("leaves must be append-only")
	}

	// Off: nothing is stamped, proofs still served.
	off := &Service{DB: db, Sources: s.Sources}
	if b, err := off.RunOnce(ctx); b != nil || err != nil {
		t.Fatal("off service stamped")
	}
	if _, err := off.Proof(ctx, KindEscrow, "esc-1"); err != nil {
		t.Fatal(err)
	}
}

func TestStampNeedsOneCalendar(t *testing.T) {
	c := &Calendars{URLs: []string{"http://127.0.0.1:1"}, Client: &http.Client{Timeout: time.Second}}
	if _, _, err := c.Stamp(context.Background(), [32]byte{}); err == nil {
		t.Fatal("stamp with no calendar answering")
	}
}

func TestFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := FromEnv(env(nil))
	if err != nil || c.On || c.Every != time.Hour || len(c.Calendars) != 3 {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = FromEnv(env(map[string]string{"FARMEXC_ANCHOR": "opentimestamps", "FARMEXC_ANCHOR_EVERY": "30m", "FARMEXC_ANCHOR_CALENDARS": "https://x.example/, https://y.example"}))
	if err != nil || !c.On || c.Every != 30*time.Minute || strings.Join(c.Calendars, " ") != "https://x.example https://y.example" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []map[string]string{{"FARMEXC_ANCHOR": "eth"}, {"FARMEXC_ANCHOR_EVERY": "1m"}, {"FARMEXC_ANCHOR_CALENDARS": "http://x"}} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}
