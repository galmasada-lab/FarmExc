package risk

import (
	"errors"
	"sort"

	"github.com/galmasada-lab/farmexc/engine/book"
)

// OpenOrder is a resting (or pending stop) order as the risk engine sees it.
type OpenOrder struct {
	Symbol     string
	ID         uint64
	Side       book.Side
	Type       book.OrderType
	PriceCents int64 // 0 for market and stop-market orders
	Qty        int64 // total quantity
	Filled     int64
}

// OpenOrders returns the account's open orders, by symbol then order id.
func (e *Engine) OpenOrders(account string) []OpenOrder {
	a := e.acct(account)
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]OpenOrder, 0, len(a.orders))
	for k, o := range a.orders {
		if o.qty-o.filled <= 0 {
			continue
		}
		c, ok := product(k.sym)
		if !ok {
			continue
		}
		out = append(out, OpenOrder{Symbol: k.sym, ID: k.id, Side: o.side, Type: o.typ,
			PriceCents: c.Product.ToCents(o.price), Qty: o.qty, Filled: o.filled})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Symbol != out[j].Symbol {
			return out[i].Symbol < out[j].Symbol
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Preview is what a new order would do to an account's figures, without submitting it.
type Preview struct {
	Now, After Figures
	// NotionalCents is qty × limit price × contract size (0 for orders without a limit price).
	NotionalCents int64
	// MaxFeeCents is the largest fee the order can cost (every contract charged the taker fee).
	MaxFeeCents int64
	// Decision is nil when the pre-trade check would accept the order now, else the reason.
	Decision error
}

// PreviewNew answers "what if" for a new order with the same rules as CheckNew. The answer is
// advisory: the real check runs again when the order is submitted.
func (e *Engine) PreviewNew(account string, cmd book.Command) (Preview, error) {
	var pv Preview
	c, ok := product(cmd.Symbol)
	if !ok || cmd.Qty <= 0 {
		return pv, ErrOverflow
	}
	p := c.Product
	price := cmd.Price
	if cmd.Type == book.Stop {
		price = 0
	}
	if price > 0 {
		n, ok := mulAll(cmd.Qty, p.ToCents(price), p.Size)
		if !ok {
			return pv, ErrOverflow
		}
		pv.NotionalCents = n
	}
	fee, ok := mul(cmd.Qty, max(e.Fees.TakerCents, e.Fees.MakerCents))
	if !ok {
		return pv, ErrOverflow
	}
	pv.MaxFeeCents = fee
	change := map[orderKey]*order{{cmd.Symbol, 0}: {side: cmd.Side, typ: cmd.Type, price: price, qty: cmd.Qty}}
	a := e.acct(account)
	a.mu.Lock()
	now, err := e.figures(a, nil)
	var after Figures
	if err == nil {
		after, err = e.figures(a, change)
	}
	a.mu.Unlock()
	if err != nil {
		return pv, err
	}
	pv.Now, pv.After = now, after
	pv.Decision = e.check(account, change)
	if errors.Is(pv.Decision, ErrOverflow) {
		return pv, ErrOverflow
	}
	return pv, nil
}
