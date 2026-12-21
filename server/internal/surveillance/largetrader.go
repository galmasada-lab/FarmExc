package surveillance

import (
	"fmt"

	"github.com/galmasada-lab/farmexc/server/internal/risk"
)

// LargeTraderAlert turns a reportable position (risk.Engine.OnLargeTrader) into an alert for the
// operator's review queue, like a large-trader report at a regulated exchange.
func LargeTraderAlert(lt risk.LargeTrader) Alert {
	return Alert{
		Ref:      fmt.Sprintf("lt:%s:%s:t%d", lt.Account, lt.Symbol, lt.TradeID),
		Kind:     LargeTrader,
		Symbol:   lt.Symbol,
		Accounts: []string{lt.Account},
		TimeMs:   lt.TS / 1e6,
		Summary: fmt.Sprintf("%s holds %d contracts of %s (%d across the product's futures months); the reportable level is %d",
			lt.Account, lt.Position, lt.Symbol, lt.ProductPosition, lt.Level),
		Detail: map[string]int64{"position": lt.Position, "productPosition": lt.ProductPosition, "reportLevel": lt.Level, "tradeId": int64(lt.TradeID)},
	}
}
