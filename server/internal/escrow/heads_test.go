package escrow

import (
	"context"
	"testing"
)

func TestMemoryHeads(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	p := newSandbox(t, st, newClock())
	d := must(t)(p.CreateEscrow(ctx, deal("heads-1", 1000)))
	evs, _, _ := st.Events(ctx, d.ID)
	if h, _ := st.Heads(ctx); len(h) != 1 || h[d.ID] != evs[0].Hash {
		t.Fatalf("heads %v", h)
	}
}
