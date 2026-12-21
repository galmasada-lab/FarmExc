package marketmaker

import (
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/risk"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// RouterExchange adapts the sharded engine to Exchange.
type RouterExchange struct {
	Router  *shard.Router
	Horizon int
	// TradingHours, if true, leaves out contracts that are closed at now (contracts.TradingStatus),
	// so the market maker neither quotes nor sends customer orders outside trading hours.
	TradingHours bool
}

// Contracts lists the contracts the engine has a book for (and, with TradingHours, that are open).
func (x RouterExchange) Contracts(now time.Time) []contracts.Contract {
	var out []contracts.Contract
	for _, c := range contracts.All(now, x.Horizon) {
		if x.TradingHours {
			if ok, _ := c.TradingStatus(now); !ok {
				continue
			}
		}
		if _, err := x.Router.For(c.Symbol); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// Quote reads one book.
func (x RouterExchange) Quote(symbol string) (Quote, bool) {
	sh, err := x.Router.For(symbol)
	if err != nil {
		return Quote{}, false
	}
	var q Quote
	ok := false
	err = sh.Read(func(e *book.Engine) {
		b := e.Book(symbol)
		if b == nil {
			return
		}
		ok = true
		q.Status = b.Status()
		q.Settlement, _ = b.Settlement()
		q.Last, _ = b.Last()
		bids, asks := b.Depth(1)
		if len(bids) > 0 {
			q.BestBid = bids[0].Price
		}
		if len(asks) > 0 {
			q.BestAsk = asks[0].Price
		}
	})
	return q, ok && err == nil
}

// Submit sends a command to the symbol's shard.
func (x RouterExchange) Submit(cmd book.Command) ([]book.Event, error) {
	sh, err := x.Router.For(cmd.Symbol)
	if err != nil {
		return nil, err
	}
	return sh.Submit(cmd)
}

// RiskLedger adapts the risk engine (live positions and open orders) to Ledger.
type RiskLedger struct{ Risk *risk.Engine }

// OpenOrders lists the account's resting orders.
func (l RiskLedger) OpenOrders(account string) []OpenOrder {
	var out []OpenOrder
	for _, o := range l.Risk.OpenOrders(account) {
		out = append(out, OpenOrder{Symbol: o.Symbol, ID: o.ID, Side: o.Side})
	}
	return out
}

// Position is the account's net lots in symbol.
func (l RiskLedger) Position(account, symbol string) int64 {
	for _, p := range l.Risk.Positions(account) {
		if p.Symbol == symbol {
			return p.NetQty
		}
	}
	return 0
}
