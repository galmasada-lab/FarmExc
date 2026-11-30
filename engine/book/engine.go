package book

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
}

// Engine routes sequenced commands to per-instrument books. It is single-threaded by design;
// the server runs one engine per shard goroutine.
type Engine struct {
	books   map[string]*Book
	ids     ids
	seq     uint64
	journal *bufio.Writer
}

// New returns an empty engine. If journal is non-nil every command is written to it before it is applied.
func New(journal io.Writer) *Engine {
	e := &Engine{books: make(map[string]*Book)}
	if journal != nil {
		e.journal = bufio.NewWriterSize(journal, 1<<16)
	}
	return e
}

// Flush pushes buffered journal entries to the underlying writer.
func (e *Engine) Flush() error {
	if e.journal == nil {
		return nil
	}
	return e.journal.Flush()
}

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
	e.seq++
	c.Seq = e.seq
	if e.journal != nil {
		line, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		if _, err := e.journal.Write(append(line, '\n')); err != nil {
			return nil, fmt.Errorf("journal write: %w", err)
		}
	}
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
		b.endSession(c.Settlement)
	default:
		b.emit(Event{Type: EvRejected, Reason: "unknown command"})
	}
	out := b.out
	b.out = nil
	return out
}

// Replay rebuilds an engine from a journal. fn, if non-nil, receives each command's events.
func Replay(r io.Reader, fn func(Command, []Event)) (*Engine, error) {
	e := New(nil)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var c Command
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("journal line %d: %w", e.seq+1, err)
		}
		if c.Seq != e.seq+1 {
			return nil, errors.New("journal sequence gap")
		}
		e.seq = c.Seq
		ev := e.apply(c)
		if fn != nil {
			fn(c, ev)
		}
	}
	return e, sc.Err()
}
