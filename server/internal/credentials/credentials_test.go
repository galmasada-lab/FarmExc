package credentials

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestHashAndCheck(t *testing.T) {
	h1, err := Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := Hash("correct horse battery")
	if h1 == h2 {
		t.Fatal("same hash twice: salt not random")
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected PHC string %q", h1)
	}
	if strings.Contains(h1, "correct") {
		t.Fatal("password visible in the hash")
	}
	for pw, want := range map[string]bool{"correct horse battery": true, "correct horse batterY": false, "": false} {
		if ok, err := Check(h1, pw); err != nil || ok != want {
			t.Fatalf("Check(%q) = %v, %v; want %v", pw, ok, err, want)
		}
	}
	for _, bad := range []string{"", "$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=19$m=1,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=9999999,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=16$m=19456,t=2,p=1$c2FsdA$aGFzaA"} {
		if _, err := Check(bad, "x"); err == nil {
			t.Fatalf("Check accepted malformed %q", bad)
		}
	}
}

func TestPolicy(t *testing.T) {
	for pw, ok := range map[string]bool{
		"short":                    false,
		"exactly10!":               true,
		"ten-émoji-ok":             true,
		"my-farm-name-pw":          false, // contains the account name
		"My-FARM-NAME-again":       false, // in any case
		strings.Repeat("a", 257):   false,
		"\xff\xfe-not-utf8-text":   false,
		"Green Valley 2026 spring": true,
	} {
		if got := PolicyProblem("farm-name", pw) == ""; got != ok {
			t.Errorf("policy(%q) ok=%v, want %v", pw, got, ok)
		}
	}
}

func store(t *testing.T, now func() time.Time) *Store {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return &Store{DB: l.DB, Now: now}
}

func TestStoreRegisterVerifyLockout(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	s := store(t, clock)
	ctx := context.Background()

	if err := s.Register(ctx, "green-farm", "spring-wheat-2026"); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(ctx, "green-farm", "other-password-1"); !errors.Is(err, ErrTaken) {
		t.Fatalf("second register: %v", err)
	}
	if err := s.Register(ctx, "short-pw", "short"); err == nil {
		t.Fatal("weak password stored")
	}
	if err := s.Verify(ctx, "green-farm", "spring-wheat-2026"); err != nil {
		t.Fatalf("right password: %v", err)
	}
	if err := s.Verify(ctx, "nobody-here", "spring-wheat-2026"); !errors.Is(err, ErrWrong) {
		t.Fatalf("unknown account: %v", err)
	}
	var stored string
	s.DB.QueryRow(`SELECT hash FROM account_credentials WHERE account='green-farm'`).Scan(&stored)
	if strings.Contains(stored, "spring") || !strings.HasPrefix(stored, "$argon2id$") {
		t.Fatalf("stored %q", stored)
	}
	// The table refuses anything that is not an argon2id hash.
	if _, err := s.DB.Exec(`INSERT INTO account_credentials VALUES ('plain-text', 'hunter2', 0)`); err == nil {
		t.Fatal("plain-text password accepted by the table")
	}

	for i := 0; i < MaxFailures; i++ {
		if err := s.Verify(ctx, "green-farm", "wrong-password-x"); !errors.Is(err, ErrWrong) {
			t.Fatalf("wrong #%d: %v", i, err)
		}
		advance(time.Second)
	}
	if err := s.Verify(ctx, "green-farm", "spring-wheat-2026"); !errors.Is(err, ErrLocked) {
		t.Fatalf("after %d failures: %v, want locked", MaxFailures, err)
	}
	advance(FailureWindow)
	if err := s.Verify(ctx, "green-farm", "spring-wheat-2026"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
	// A success clears the count.
	for i := 0; i < MaxFailures-1; i++ {
		s.Verify(ctx, "green-farm", "wrong-password-x")
	}
	s.Verify(ctx, "green-farm", "spring-wheat-2026")
	if err := s.Verify(ctx, "green-farm", "wrong-password-x"); !errors.Is(err, ErrWrong) {
		t.Fatalf("count not cleared by a success: %v", err)
	}
}

// Many logins at once: every one is answered correctly and no more than MaxConcurrentHashes
// hashes run together (memory bound).
func TestConcurrentVerify(t *testing.T) {
	s := store(t, nil)
	ctx := context.Background()
	if err := s.Register(ctx, "busy-farm", "harvest-time-2026"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pw := "harvest-time-2026"
			if i%2 == 1 {
				pw = "wrong-guess-2026"
			}
			err := s.Verify(ctx, "busy-farm", pw)
			if (i%2 == 0) != (err == nil) {
				errs <- err
			}
			if n := len(s.sem); n > MaxConcurrentHashes {
				errs <- errors.New("too many hashes at once")
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, ErrLocked) { // 12 failures may lock before the last successes
			t.Fatal(err)
		}
	}
	var _ *sql.DB = s.DB
}
