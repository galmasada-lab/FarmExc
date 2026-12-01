package marketdata

import (
	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// OrderEvent is an engine event concerning the caller.
type OrderEvent struct {
	Type       string `json:"type"`
	Seq        uint64 `json:"seq"`
	Symbol     string `json:"symbol"`
	OrderID    uint64 `json:"orderId,omitempty"`
	Role       string `json:"role,omitempty"` // trades: taker | maker
	Side       string `json:"side,omitempty"` // trades: the caller's side
	Qty        int64  `json:"qty,omitempty"`
	PriceCents int64  `json:"priceCents,omitempty"`
	TradeID    uint64 `json:"tradeId,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// Visible keeps the events that concern account and converts prices to cents. Other accounts'
// identities and order IDs are never disclosed.
func Visible(ev []book.Event, account string, p contracts.Product) []OrderEvent {
	out := []OrderEvent{}
	for _, e := range ev {
		o := OrderEvent{Type: e.Type.String(), Seq: e.Seq, Symbol: e.Symbol, Qty: e.Qty, Reason: e.Reason}
		if e.Price > 0 {
			o.PriceCents = p.ToCents(e.Price)
		}
		switch {
		case e.Type == book.EvTrade && e.Account == account:
			o.OrderID, o.Role, o.Side, o.TradeID = e.OrderID, "taker", e.TakerSide.String(), e.TradeID
		case e.Type == book.EvTrade && e.MakerAccount == account:
			o.OrderID, o.Role, o.Side, o.TradeID = e.MakerID, "maker", (-e.TakerSide).String(), e.TradeID
		case e.Type != book.EvTrade && e.Account == account:
			o.OrderID = e.OrderID
		default:
			continue
		}
		out = append(out, o)
	}
	return out
}
