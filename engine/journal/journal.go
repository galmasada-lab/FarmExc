// Package journal is the durable, tamper-evident write-ahead log for the matching engine,
// plus snapshots and crash recovery.
//
// File format (journal.log): one JSON record per line, {"h":"<sha256 hex>","c":<command>}.
// h = SHA-256(previous h || command JSON); the first record chains from 32 zero bytes, so
// editing, removing or reordering any record breaks every hash after it.
//
// Durability: Append writes into a buffer; Sync flushes and fsyncs. With SyncEvery = N the
// writer fsyncs after every N records (group commit). The server must call Sync before it
// acknowledges orders to clients, so nothing acknowledged can be lost.
package journal

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/galmasada-lab/farmexc/engine/book"
)

// ErrTampered means a record's hash does not match its content and position.
var ErrTampered = errors.New("journal: hash chain broken (record edited, removed or reordered)")

type record struct {
	H string          `json:"h"`
	C json.RawMessage `json:"c"`
}

func chain(prev [32]byte, cmd []byte) [32]byte {
	h := sha256.New()
	h.Write(prev[:])
	h.Write(cmd)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// State describes a verified journal.
type State struct {
	Seq      uint64   // last valid command sequence
	Hash     [32]byte // chain hash after that command
	Size     int64    // bytes of complete, valid records
	TornTail bool     // an incomplete final record (crash mid-write) was found and must be dropped
}

// Read verifies the whole journal and calls fn for every command with Seq > after.
// at, if non-nil, receives the chain hash at each sequence (used to match snapshots).
// A missing file is an empty journal.
func Read(path string, after uint64, fn func(book.Command) error, at func(seq uint64, h [32]byte)) (State, error) {
	var st State
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] != '\n' {
			// Final line without newline: the process died while writing it.
			st.TornTail = true
			return st, nil
		}
		if errors.Is(err, io.EOF) {
			return st, nil
		}
		if err != nil {
			return st, err
		}
		var rec record
		if err := json.Unmarshal(bytes.TrimSuffix(line, []byte{'\n'}), &rec); err != nil {
			return st, fmt.Errorf("journal: record %d unreadable: %w", st.Seq+1, err)
		}
		want := chain(st.Hash, rec.C)
		if rec.H != hex.EncodeToString(want[:]) {
			return st, fmt.Errorf("%w at record %d", ErrTampered, st.Seq+1)
		}
		var c book.Command
		if err := json.Unmarshal(rec.C, &c); err != nil {
			return st, fmt.Errorf("journal: command %d unreadable: %w", st.Seq+1, err)
		}
		if c.Seq != st.Seq+1 {
			return st, fmt.Errorf("journal: sequence %d follows %d", c.Seq, st.Seq)
		}
		st.Seq, st.Hash = c.Seq, want
		st.Size += int64(len(line))
		if at != nil {
			at(st.Seq, st.Hash)
		}
		if c.Seq > after && fn != nil {
			if err := fn(c); err != nil {
				return st, err
			}
		}
	}
}

// Options tune durability.
type Options struct {
	SyncEvery int // fsync after this many records; 0 = only on explicit Sync/Close
}

// Writer appends hash-chained records. It implements book.Journal.
type Writer struct {
	f         *os.File
	bw        *bufio.Writer
	prev      [32]byte
	seq       uint64
	pending   int
	syncEvery int
	syncs     int
}

// OpenWriter continues the journal described by st (from Read), dropping any torn tail.
func OpenWriter(path string, st State, opts Options) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o640)
	if err != nil {
		return nil, err
	}
	if err := f.Truncate(st.Size); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(st.Size, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return &Writer{f: f, bw: bufio.NewWriterSize(f, 1<<20), prev: st.Hash, seq: st.Seq, syncEvery: opts.SyncEvery}, nil
}

// Append writes one sequenced command.
func (w *Writer) Append(c book.Command) error {
	if c.Seq != w.seq+1 {
		return fmt.Errorf("journal: append seq %d after %d", c.Seq, w.seq)
	}
	cmd, err := json.Marshal(c)
	if err != nil {
		return err
	}
	h := chain(w.prev, cmd)
	line, err := json.Marshal(record{H: hex.EncodeToString(h[:]), C: cmd})
	if err != nil {
		return err
	}
	if _, err := w.bw.Write(append(line, '\n')); err != nil {
		return err
	}
	w.prev, w.seq = h, c.Seq
	w.pending++
	if w.syncEvery > 0 && w.pending >= w.syncEvery {
		return w.Sync()
	}
	return nil
}

// Sync makes every appended record durable.
func (w *Writer) Sync() error {
	if err := w.bw.Flush(); err != nil {
		return err
	}
	if w.pending == 0 {
		return nil
	}
	if err := w.f.Sync(); err != nil {
		return err
	}
	w.pending = 0
	w.syncs++
	return nil
}

// Close syncs and closes the file.
func (w *Writer) Close() error {
	if err := w.Sync(); err != nil {
		w.f.Close()
		return err
	}
	return w.f.Close()
}

// Seq is the last appended sequence; Hash the chain hash after it.
func (w *Writer) Seq() uint64       { return w.seq }
func (w *Writer) Hash() [32]byte    { return w.prev }
func (w *Writer) SyncCount() int    { return w.syncs }
func (w *Writer) PendingCount() int { return w.pending }
