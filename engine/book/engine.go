package book

import (
	"fmt"
	"sort"
)

// CmdKind enumerates engine commands.
type CmdKind uint8

const (
	CmdAddInstrument CmdKind = iota + 1
	CmdNewOrder
	CmdCancel
	CmdReplace
	CmdHalt
	CmdResume
	CmdEndSession
	CmdSpread     // spread order across Symbol and Symbol2 (spread.go)
	CmdBlockTrade // EFP futures leg between Account and Account2 (spread.go)
)

// Command is the only way to change engine state. Commands are journalled before they are applied.
type Command struct {
	Kind       CmdKind   `json:"k"`
	Seq        uint64    `json:"q"` // assigned by the engine
	TS         int64     `json:"ts,omitempty"`
	Symbol     string    `json:"s"`
	Spec       *Spec     `json:"spec,omitempty"`
	Account    string    `json:"a,omitempty"`
	Side       Side      `json:"sd,omitempty"`
	Type       OrderType `json:"t,omitempty"`
	TIF        TIF       `json:"tif,omitempty"`
	Price      int64     `json:"p,omitempty"`
	StopPrice  int64     `json:"sp,omitempty"`
	Qty        int64     `json:"qty,omitempty"`
	Display    int64     `json:"d,omitempty"`
	OrderID    uint64    `json:"id,omitempty"`
	Settlement int64     `json:"st,omitempty"`
	Reason     string    `json:"r,omitempty"`
	Symbol2    string    `json:"s2,omitempty"` // spread: the second leg
	Account2   string    `json:"a2,omitempty"` // block trade: the seller
}

// Journal receives every command, already sequenced, before it is applied (write-ahead).
type Journal interface {
	Append(Command) error
}

// Engine routes sequenced commands to per-instrument books. It is single-threaded by design;
// the server runs one engine per shard goroutine.
type Engine struct {
	books   map[string]*Book
	ids     ids
	seq     uint64
	journal Journal
}

// New returns an empty engine. If journal is non-nil every command is appended to it before it is applied.
func New(journal Journal) *Engine {
	return &Engine{books: make(map[string]*Book), journal: journal}
}

// SetJournal attaches a journal after a restore.
func (e *Engine) SetJournal(j Journal) { e.journal = j }

// Book returns the book for a symbol, or nil.
func (e *Engine) Book(symbol string) *Book { return e.books[symbol] }

// Symbols lists instruments in sorted order.
func (e *Engine) Symbols() []string {
	out := make([]string, 0, len(e.books))
	for s := range e.books {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Seq is the last applied command sequence.
func (e *Engine) Seq() uint64 { return e.seq }

// Apply sequences, journals and executes one command, returning the events it produced.
// The returned slice is owned by the caller.
func (e *Engine) Apply(c Command) ([]Event, error) {
	c.Seq = e.seq + 1
	if e.journal != nil {
		if err := e.journal.Append(c); err != nil {
			return nil, fmt.Errorf("journal append: %w", err)
		}
	}
	e.seq = c.Seq
	return e.apply(c), nil
}

// ApplyJournalled re-applies a command read back from a journal during recovery.
// It is never written to the journal again and must continue the sequence exactly.
func (e *Engine) ApplyJournalled(c Command) ([]Event, error) {
	if c.Seq != e.seq+1 {
		return nil, fmt.Errorf("journal sequence gap: have %d, got %d", e.seq, c.Seq)
	}
	e.seq = c.Seq
	return e.apply(c), nil
}

func (e *Engine) apply(c Command) []Event {
	if c.Kind == CmdAddInstrument {
		ev := Event{Seq: c.Seq, Symbol: c.Symbol, Type: EvInstrumentAdded}
		switch {
		case c.Spec == nil || c.Spec.Symbol == "" || c.Spec.Symbol != c.Symbol:
			ev.Type, ev.Reason = EvRejected, "invalid instrument spec"
		case e.books[c.Symbol] != nil:
			ev.Type, ev.Reason = EvRejected, "instrument exists"
		default:
			e.books[c.Symbol] = newBook(*c.Spec, &e.ids)
		}
		return []Event{ev}
	}
	switch c.Kind {
	case CmdSpread:
		return e.spread(c)
	case CmdBlockTrade:
		return e.blockTrade(c)
	}
	b := e.books[c.Symbol]
	if b == nil {
		return []Event{{Type: EvRejected, Seq: c.Seq, Symbol: c.Symbol, OrderID: c.OrderID, Account: c.Account, Reason: "unknown instrument"}}
	}
	b.cmd = c.Seq
	b.out = nil
	switch c.Kind {
	case CmdNewOrder:
		e.ids.order++
		b.newOrder(&Order{ID: e.ids.order, Account: c.Account, Side: c.Side, Type: c.Type, TIF: c.TIF,
			Price: c.Price, StopPrice: c.StopPrice, Qty: c.Qty, Display: c.Display})
	case CmdCancel:
		b.cancel(c.OrderID, c.Account)
	case CmdReplace:
		b.replace(c.OrderID, c.Account, c.Price, c.Qty)
	case CmdHalt:
		b.status = Halted
		b.emit(Event{Type: EvHalted, Reason: c.Reason})
	case CmdResume:
		b.status = Open
		if c.Price > 0 { // reopening reference price resets the dynamic band
			b.last, b.hasLast = c.Price, true
		}
		b.emit(Event{Type: EvResumed, Reason: c.Reason, Price: c.Price})
		b.triggerStops()
	case CmdEndSession:
		b.endSession(c.Settlement, c.Reason, c.Spec)
	default:
		b.emit(Event{Type: EvRejected, Reason: "unknown command"})
	}
	out := b.out
	b.out = nil
	return out
}
