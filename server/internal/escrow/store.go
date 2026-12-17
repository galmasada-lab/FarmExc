package escrow

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var errDuplicateRef = errors.New("duplicate escrow reference")

// Store keeps escrows, their audit chains and the webhook receipts. MemoryStore serves tests and
// development; PGStore (pgstore.go) is the production store in the ledger database.
type Store interface {
	// Insert stores a new escrow and its first audit event; errDuplicateRef if the provider
	// already has an escrow for the reference.
	Insert(ctx context.Context, d Deal, first Event) (Deal, error)
	Get(ctx context.Context, id string) (Deal, error)
	ByReference(ctx context.Context, provider, kind, dealID string) (Deal, error)
	ByProviderRef(ctx context.Context, provider, ref string) (Deal, error)
	// List returns escrows, newest first; status "" = all.
	List(ctx context.Context, status Status, limit int) ([]Deal, error)
	// Update locks the escrow, runs fn on a copy and, if fn succeeds, saves the copy and appends
	// fn's event to the audit chain atomically.
	Update(ctx context.Context, id string, fn func(*Deal) (Event, error)) (Deal, error)
	// Events returns the audit chain oldest first and whether its hashes verify.
	Events(ctx context.Context, id string) ([]Event, bool, error)
	// RecordWebhook stores a webhook receipt once; it reports false if (provider, event id) was
	// already recorded.
	RecordWebhook(ctx context.Context, w WebhookRecord) (bool, error)
	// WebhookSeen reports whether the event was already processed.
	WebhookSeen(ctx context.Context, provider, eventID string) (bool, error)
}

// WebhookRecord is one processed webhook (the body itself is not kept, only its SHA-256).
type WebhookRecord struct {
	Provider   string `json:"provider"`
	EventID    string `json:"eventId"`
	Type       string `json:"type"`
	DealID     string `json:"dealId,omitempty"`
	Outcome    string `json:"outcome"` // applied | ignored: <reason>
	BodySHA256 string `json:"bodySha256"`
	AtMs       int64  `json:"atMs"`
}

type memDeal struct {
	d      Deal
	bodies []string
	hashes []string
}

// MemoryStore is an in-memory Store (tests, development). Data is lost on restart.
type MemoryStore struct {
	mu       sync.Mutex
	deals    map[string]*memDeal
	order    []string
	webhooks map[string]WebhookRecord
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{deals: map[string]*memDeal{}, webhooks: map[string]WebhookRecord{}}
}

func clone(d Deal) Deal {
	b, err := json.Marshal(d)
	if err != nil {
		panic(err)
	}
	var out Deal
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

// Insert implements Store.
func (m *MemoryStore) Insert(_ context.Context, d Deal, first Event) (Deal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.deals {
		if x.d.Provider == d.Provider && x.d.Reference.Kind == d.Reference.Kind && x.d.Reference.DealID == d.Reference.DealID {
			return Deal{}, errDuplicateRef
		}
	}
	body, err := first.Seal(1, "")
	if err != nil {
		return Deal{}, err
	}
	m.deals[d.ID] = &memDeal{d: clone(d), bodies: []string{body}, hashes: []string{first.Hash}}
	m.order = append(m.order, d.ID)
	return clone(d), nil
}

// Get implements Store.
func (m *MemoryStore) Get(_ context.Context, id string) (Deal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.deals[id]
	if !ok {
		return Deal{}, ErrNotFound
	}
	return clone(x.d), nil
}

func (m *MemoryStore) find(match func(Deal) bool) (Deal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.deals {
		if match(x.d) {
			return clone(x.d), nil
		}
	}
	return Deal{}, ErrNotFound
}

// ByReference implements Store.
func (m *MemoryStore) ByReference(_ context.Context, provider, kind, dealID string) (Deal, error) {
	return m.find(func(d Deal) bool {
		return d.Provider == provider && d.Reference.Kind == kind && d.Reference.DealID == dealID
	})
}

// ByProviderRef implements Store.
func (m *MemoryStore) ByProviderRef(_ context.Context, provider, ref string) (Deal, error) {
	return m.find(func(d Deal) bool { return d.Provider == provider && d.ProviderRef == ref })
}

// List implements Store.
func (m *MemoryStore) List(_ context.Context, status Status, limit int) ([]Deal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Deal{}
	for i := len(m.order) - 1; i >= 0 && len(out) < limit; i-- {
		if d := m.deals[m.order[i]].d; status == "" || d.Status == status {
			out = append(out, clone(d))
		}
	}
	return out, nil
}

// Update implements Store.
func (m *MemoryStore) Update(_ context.Context, id string, fn func(*Deal) (Event, error)) (Deal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.deals[id]
	if !ok {
		return Deal{}, ErrNotFound
	}
	d := clone(x.d)
	ev, err := fn(&d)
	if err != nil {
		return Deal{}, err
	}
	body, err := ev.Seal(int64(len(x.hashes)+1), x.hashes[len(x.hashes)-1])
	if err != nil {
		return Deal{}, err
	}
	x.d, x.bodies, x.hashes = clone(d), append(x.bodies, body), append(x.hashes, ev.Hash)
	return d, nil
}

// Events implements Store.
func (m *MemoryStore) Events(_ context.Context, id string) ([]Event, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.deals[id]
	if !ok {
		return nil, false, ErrNotFound
	}
	return decodeEvents(x.bodies, x.hashes)
}

func decodeEvents(bodies, hashes []string) ([]Event, bool, error) {
	out := make([]Event, 0, len(bodies))
	for i, b := range bodies {
		var e Event
		if err := json.Unmarshal([]byte(b), &e); err != nil {
			return nil, false, err
		}
		e.Hash = hashes[i]
		out = append(out, e)
	}
	return out, VerifyChain(bodies, hashes) == nil, nil
}

// RecordWebhook implements Store.
func (m *MemoryStore) RecordWebhook(_ context.Context, w WebhookRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := w.Provider + "\x00" + w.EventID
	if _, ok := m.webhooks[k]; ok {
		return false, nil
	}
	m.webhooks[k] = w
	return true, nil
}

// WebhookSeen implements Store.
func (m *MemoryStore) WebhookSeen(_ context.Context, provider, eventID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.webhooks[provider+"\x00"+eventID]
	return ok, nil
}

// Webhooks returns the recorded webhooks sorted by time (tests and the operator).
func (m *MemoryStore) Webhooks() []WebhookRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]WebhookRecord, 0, len(m.webhooks))
	for _, w := range m.webhooks {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AtMs < out[j].AtMs })
	return out
}

// Heads returns each escrow's latest audit-chain hash (the anchor source, package anchor).
func (m *MemoryStore) Heads(_ context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for id, x := range m.deals {
		out[id] = x.hashes[len(x.hashes)-1]
	}
	return out, nil
}
