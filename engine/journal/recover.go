package journal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/galmasada-lab/farmexc/engine/book"
)

const (
	journalFile  = "journal.log"
	snapshotFile = "snapshot.json"
)

// Path returns the journal file inside a journal directory.
func Path(dir string) string { return filepath.Join(dir, journalFile) }

type snapshotFileFormat struct {
	Snapshot    json.RawMessage `json:"snapshot"`
	Sum         string          `json:"sum"`         // SHA-256 of Snapshot bytes
	JournalHash string          `json:"journalHash"` // chain hash at Snapshot.Seq
}

// SaveSnapshot writes a snapshot atomically (temp file, fsync, rename, directory fsync).
func SaveSnapshot(dir string, s *book.Snapshot, journalHash [32]byte) error {
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	out, err := json.Marshal(snapshotFileFormat{Snapshot: body, Sum: hex.EncodeToString(sum[:]), JournalHash: hex.EncodeToString(journalHash[:])})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, snapshotFile)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// LoadSnapshot reads and verifies the snapshot; (nil, zero, nil) if none exists.
func LoadSnapshot(dir string) (*book.Snapshot, [32]byte, error) {
	var h [32]byte
	raw, err := os.ReadFile(filepath.Join(dir, snapshotFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, h, nil
	}
	if err != nil {
		return nil, h, err
	}
	var f snapshotFileFormat
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, h, fmt.Errorf("snapshot unreadable: %w", err)
	}
	sum := sha256.Sum256(f.Snapshot)
	if hex.EncodeToString(sum[:]) != f.Sum {
		return nil, h, errors.New("snapshot checksum mismatch")
	}
	jh, err := hex.DecodeString(f.JournalHash)
	if err != nil || len(jh) != 32 {
		return nil, h, errors.New("snapshot journal hash malformed")
	}
	copy(h[:], jh)
	var s book.Snapshot
	if err := json.Unmarshal(f.Snapshot, &s); err != nil {
		return nil, h, fmt.Errorf("snapshot body unreadable: %w", err)
	}
	return &s, h, nil
}

// Recovered reports what recovery did.
type Recovered struct {
	FromSnapshot uint64 // snapshot sequence used (0 = none)
	Replayed     int    // journal commands applied after the snapshot
	TornTail     bool   // an incomplete final record was dropped
}

// Recover rebuilds the engine from dir: latest snapshot, then every journal record after it.
// It returns the engine with a journal writer attached, ready to accept new commands.
func Recover(dir string, opts Options) (*book.Engine, *Writer, Recovered, error) {
	var rep Recovered
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, nil, rep, err
	}
	snap, snapHash, err := LoadSnapshot(dir)
	if err != nil {
		return nil, nil, rep, err
	}
	e := book.New(nil)
	var after uint64
	if snap != nil {
		if e, err = book.Restore(snap); err != nil {
			return nil, nil, rep, err
		}
		after, rep.FromSnapshot = snap.Seq, snap.Seq
	}
	matched := snap == nil || snap.Seq == 0
	st, err := Read(filepath.Join(dir, journalFile), after,
		func(c book.Command) error {
			_, err := e.ApplyJournalled(c)
			rep.Replayed++
			return err
		},
		func(seq uint64, h [32]byte) {
			if snap != nil && seq == snap.Seq {
				matched = h == snapHash
			}
		})
	if err != nil {
		return nil, nil, rep, err
	}
	if snap != nil && st.Seq < snap.Seq {
		return nil, nil, rep, fmt.Errorf("journal ends at %d, before snapshot %d", st.Seq, snap.Seq)
	}
	if !matched {
		return nil, nil, rep, errors.New("snapshot does not belong to this journal")
	}
	rep.TornTail = st.TornTail
	w, err := OpenWriter(filepath.Join(dir, journalFile), st, opts)
	if err != nil {
		return nil, nil, rep, err
	}
	e.SetJournal(w)
	return e, w, rep, nil
}

// Checkpoint makes the journal durable and writes a snapshot of the engine at its current sequence.
func Checkpoint(dir string, e *book.Engine, w *Writer) error {
	if err := w.Sync(); err != nil {
		return err
	}
	if e.Seq() != w.Seq() {
		return fmt.Errorf("engine at %d but journal at %d", e.Seq(), w.Seq())
	}
	return SaveSnapshot(dir, e.Snapshot(), w.Hash())
}
