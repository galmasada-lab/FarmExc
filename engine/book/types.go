// Package book implements the FarmExc limit order book and matching engine.
// All prices are integer ticks and all quantities integer lots (see ARCHITECTURE.md D3).
package book

// Side of an order.
type Side int8

const (
	Buy  Side = 1
	Sell Side = -1
)

func (s Side) String() string {
	switch s {
	case Buy:
		return "buy"
	case Sell:
		return "sell"
	}
	return "invalid"
}

// OrderType of an order.
type OrderType uint8

const (
	Limit OrderType = iota + 1
	Market
	Stop      // becomes Market when triggered
	StopLimit // becomes Limit when triggered
)

// TIF is the time in force.
type TIF uint8

const (
	GTC TIF = iota + 1
	DAY
	IOC
	FOK
)

// MatchAlgo selects how resting liquidity at one price is allocated.
type MatchAlgo uint8

const (
	FIFO MatchAlgo = iota
	ProRata
)

// Status of an instrument.
type Status uint8

const (
	Open Status = iota
	Halted
)

// MaxQty bounds any single quantity so pro-rata products cannot overflow int64.
const MaxQty int64 = 1_000_000_000

// Spec configures one instrument.
type Spec struct {
	Symbol           string    `json:"symbol"`
	Algo             MatchAlgo `json:"algo"`
	MaxOrderQty      int64     `json:"maxOrderQty"`      // 0 = MaxQty
	PriceLimit       int64     `json:"priceLimit"`       // ticks from settlement; 0 = none
	DynamicBand      int64     `json:"dynamicBand"`      // ticks from reference per aggressive order; 0 = none
	MarketProtection int64     `json:"marketProtection"` // ticks; 0 = unprotected
	Settlement       int64     `json:"settlement"`       // initial settlement price; 0 = none
}

// Order is a live order. Fields after Filled are engine-internal.
type Order struct {
	ID        uint64
	Account   string
	Side      Side
	Type      OrderType
	TIF       TIF
	Price     int64
	StopPrice int64
	Qty       int64
	Display   int64 // iceberg peak; 0 = fully visible
	Filled    int64

	visible    int64
	seq        uint64
	lvl        *level
	prev, next *Order
}

// Remaining unfilled quantity.
func (o *Order) Remaining() int64 { return o.Qty - o.Filled }

func (o *Order) peak() int64 {
	if o.Display > 0 && o.Display < o.Remaining() {
		return o.Display
	}
	return o.Remaining()
}

// EventType enumerates engine output.
type EventType uint8

const (
	EvAccepted EventType = iota + 1
	EvRejected
	EvTrade
	EvCancelled
	EvAmended
	EvTriggered
	EvHalted
	EvResumed
	EvSessionEnded
	EvInstrumentAdded
)

var evNames = [...]string{"", "accepted", "rejected", "trade", "cancelled", "amended", "triggered", "halted", "resumed", "session_ended", "instrument_added"}

func (t EventType) String() string {
	if int(t) < len(evNames) {
		return evNames[t]
	}
	return "unknown"
}

// Event is one engine output record. Unused fields are zero.
type Event struct {
	Type    EventType `json:"type"`
	Seq     uint64    `json:"seq"` // command sequence that produced it
	Symbol  string    `json:"symbol"`
	OrderID uint64    `json:"orderId,omitempty"`
	Account string    `json:"account,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Qty     int64     `json:"qty,omitempty"` // trade qty, or qty cancelled
	Price   int64     `json:"price,omitempty"`

	TradeID      uint64 `json:"tradeId,omitempty"`
	MakerID      uint64 `json:"makerId,omitempty"`
	MakerAccount string `json:"makerAccount,omitempty"`
	TakerSide    Side   `json:"takerSide,omitempty"`
}

// Level is a public depth snapshot row.
type Level struct {
	Price  int64 `json:"price"`
	Qty    int64 `json:"qty"` // visible quantity
	Orders int   `json:"orders"`
}
