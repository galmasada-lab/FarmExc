package anchor

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
)

// OpenTimestamps proof format (https://github.com/opentimestamps/python-opentimestamps,
// opentimestamps/core/timestamp.py and op.py). A timestamp is a tree: from a message, operations
// (append, prepend, hash, ...) lead to new messages, and attestations say where a message was
// committed (a calendar's pending promise, or a Bitcoin block header's Merkle root).

// FileMagic starts every .ots file.
var FileMagic = []byte("\x00OpenTimestamps\x00\x00Proof\x00\xbf\x89\xe2\xe8\x84\xe8\x92\x94")

const (
	opSHA1      = 0x02
	opRIPEMD160 = 0x03
	opSHA256    = 0x08
	opKECCAK256 = 0x67
	opAppend    = 0xf0
	opPrepend   = 0xf1
	opReverse   = 0xf2
	opHexlify   = 0xf3
)

var (
	tagPending  = []byte{0x83, 0xdf, 0xe3, 0x0d, 0x2e, 0xf9, 0x0c, 0x8e}
	tagBitcoin  = []byte{0x05, 0x88, 0x96, 0x0d, 0x73, 0xd7, 0x19, 0x01}
	errOTS      = errors.New("anchor: malformed OpenTimestamps proof")
	maxOTSBytes = 64 << 10
)

// Op is one operation; Arg is set for append and prepend.
type Op struct {
	Tag byte
	Arg []byte
}

func (o Op) key() []byte { return append([]byte{o.Tag}, o.Arg...) }

// apply runs the operation on msg; ok is false for operations this package does not execute.
func (o Op) apply(msg []byte) ([]byte, bool) {
	switch o.Tag {
	case opAppend:
		return append(append([]byte(nil), msg...), o.Arg...), true
	case opPrepend:
		return append(append([]byte(nil), o.Arg...), msg...), true
	case opSHA256:
		s := sha256.Sum256(msg)
		return s[:], true
	case opReverse:
		out := make([]byte, len(msg))
		for i := range msg {
			out[i] = msg[len(msg)-1-i]
		}
		return out, true
	case opHexlify:
		return []byte(hex.EncodeToString(msg)), true
	}
	return nil, false
}

// Attestation is a tag and its raw payload.
type Attestation struct {
	Tag     []byte
	Payload []byte
}

func (a Attestation) bytes() []byte {
	var b bytes.Buffer
	b.Write(a.Tag)
	writeVarBytes(&b, a.Payload)
	return b.Bytes()
}

// PendingURI is the calendar URL of a pending attestation ("" if it is not one).
func (a Attestation) PendingURI() string {
	if !bytes.Equal(a.Tag, tagPending) {
		return ""
	}
	r := bytes.NewReader(a.Payload)
	uri, err := readVarBytes(r, 1000)
	if err != nil {
		return ""
	}
	return string(uri)
}

// BitcoinHeight is the block height of a Bitcoin attestation (0 if it is not one).
func (a Attestation) BitcoinHeight() int64 {
	if !bytes.Equal(a.Tag, tagBitcoin) {
		return 0
	}
	h, err := readVarUint(bytes.NewReader(a.Payload))
	if err != nil {
		return 0
	}
	return int64(h)
}

// Edge is an operation and the timestamp of its result.
type Edge struct {
	Op    Op
	Child *Timestamp
}

// Timestamp is a proof tree from one message.
type Timestamp struct {
	Attestations []Attestation
	Edges        []Edge
}

// ParseTimestamp reads a serialized timestamp (no file header), as a calendar returns it.
func ParseTimestamp(b []byte) (*Timestamp, error) {
	if len(b) > maxOTSBytes {
		return nil, errOTS
	}
	r := bytes.NewReader(b)
	t, err := readTimestamp(r, 0)
	if err != nil {
		return nil, err
	}
	if r.Len() != 0 {
		return nil, errOTS
	}
	return t, nil
}

func readTimestamp(r *bytes.Reader, depth int) (*Timestamp, error) {
	if depth > 256 {
		return nil, errOTS
	}
	t := &Timestamp{}
	one := func(tag byte) error {
		if tag == 0x00 {
			tg := make([]byte, 8)
			if _, err := io.ReadFull(r, tg); err != nil {
				return errOTS
			}
			p, err := readVarBytes(r, 8192)
			if err != nil {
				return err
			}
			t.Attestations = append(t.Attestations, Attestation{Tag: tg, Payload: p})
			return nil
		}
		op := Op{Tag: tag}
		switch tag {
		case opAppend, opPrepend:
			a, err := readVarBytes(r, 4096)
			if err != nil {
				return err
			}
			op.Arg = a
		case opSHA1, opRIPEMD160, opSHA256, opKECCAK256, opReverse, opHexlify:
		default:
			return fmt.Errorf("%w: unknown operation 0x%02x", errOTS, tag)
		}
		child, err := readTimestamp(r, depth+1)
		if err != nil {
			return err
		}
		t.Edges = append(t.Edges, Edge{Op: op, Child: child})
		return nil
	}
	tag, err := r.ReadByte()
	if err != nil {
		return nil, errOTS
	}
	for tag == 0xff {
		cur, err := r.ReadByte()
		if err != nil {
			return nil, errOTS
		}
		if err := one(cur); err != nil {
			return nil, err
		}
		if tag, err = r.ReadByte(); err != nil {
			return nil, errOTS
		}
	}
	if err := one(tag); err != nil {
		return nil, err
	}
	return t, nil
}

// Bytes serializes the timestamp the way the reference implementation does (attestations, then
// operations, each sorted; every branch but the last prefixed by 0xff).
func (t *Timestamp) Bytes() []byte {
	var b bytes.Buffer
	t.write(&b)
	return b.Bytes()
}

func (t *Timestamp) write(b *bytes.Buffer) {
	atts := append([]Attestation(nil), t.Attestations...)
	sort.Slice(atts, func(i, j int) bool { return bytes.Compare(atts[i].bytes(), atts[j].bytes()) < 0 })
	edges := append([]Edge(nil), t.Edges...)
	sort.Slice(edges, func(i, j int) bool { return bytes.Compare(edges[i].Op.key(), edges[j].Op.key()) < 0 })
	for i, a := range atts {
		if i < len(atts)-1 || len(edges) > 0 {
			b.WriteByte(0xff)
		}
		b.WriteByte(0x00)
		b.Write(a.bytes())
	}
	for i, e := range edges {
		if i < len(edges)-1 {
			b.WriteByte(0xff)
		}
		b.WriteByte(e.Op.Tag)
		if e.Op.Tag == opAppend || e.Op.Tag == opPrepend {
			writeVarBytes(b, e.Op.Arg)
		}
		e.Child.write(b)
	}
}

// Merge adds o's attestations and operations to t (equal operations are merged recursively).
func (t *Timestamp) Merge(o *Timestamp) {
	for _, a := range o.Attestations {
		dup := false
		for _, x := range t.Attestations {
			if bytes.Equal(x.bytes(), a.bytes()) {
				dup = true
			}
		}
		if !dup {
			t.Attestations = append(t.Attestations, a)
		}
	}
	for _, e := range o.Edges {
		merged := false
		for _, x := range t.Edges {
			if bytes.Equal(x.Op.key(), e.Op.key()) {
				x.Child.Merge(e.Child)
				merged = true
			}
		}
		if !merged {
			t.Edges = append(t.Edges, e)
		}
	}
}

// Pending is a calendar's promise: the commitment (message) it will put in Bitcoin.
type Pending struct {
	URI        string
	Commitment []byte
	node       *Timestamp
}

// Pendings walks the tree from msg and lists the pending attestations it can reach.
func (t *Timestamp) Pendings(msg []byte) []Pending {
	var out []Pending
	var walk func(n *Timestamp, m []byte, depth int)
	walk = func(n *Timestamp, m []byte, depth int) {
		if depth > 256 {
			return
		}
		for _, a := range n.Attestations {
			if u := a.PendingURI(); u != "" {
				out = append(out, Pending{URI: u, Commitment: m, node: n})
			}
		}
		for _, e := range n.Edges {
			if next, ok := e.Op.apply(m); ok {
				walk(e.Child, next, depth+1)
			}
		}
	}
	walk(t, msg, 0)
	return out
}

// BitcoinHeights lists the Bitcoin block heights the tree is attested in (structure only; the
// verifier checks them against the block headers).
func (t *Timestamp) BitcoinHeights() []int64 {
	var out []int64
	var walk func(n *Timestamp, depth int)
	walk = func(n *Timestamp, depth int) {
		if depth > 256 {
			return
		}
		for _, a := range n.Attestations {
			if h := a.BitcoinHeight(); h > 0 {
				out = append(out, h)
			}
		}
		for _, e := range n.Edges {
			walk(e.Child, depth+1)
		}
	}
	walk(t, 0)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// File is the .ots file for a SHA-256 digest: header, version 1, the file-hash operation, the
// digest and the timestamp. Check it with `ots verify -d <digest> file.ots` or at
// https://opentimestamps.org.
func File(digest [32]byte, t *Timestamp) []byte {
	var b bytes.Buffer
	b.Write(FileMagic)
	b.WriteByte(0x01)
	b.WriteByte(opSHA256)
	b.Write(digest[:])
	t.write(&b)
	return b.Bytes()
}

func writeVarUint(b *bytes.Buffer, v uint64) {
	for v >= 0x80 {
		b.WriteByte(byte(v) | 0x80)
		v >>= 7
	}
	b.WriteByte(byte(v))
}

func writeVarBytes(b *bytes.Buffer, p []byte) {
	writeVarUint(b, uint64(len(p)))
	b.Write(p)
}

func readVarUint(r *bytes.Reader) (uint64, error) {
	var v uint64
	for shift := 0; shift < 64; shift += 7 {
		c, err := r.ReadByte()
		if err != nil {
			return 0, errOTS
		}
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			return v, nil
		}
	}
	return 0, errOTS
}

func readVarBytes(r *bytes.Reader, max int) ([]byte, error) {
	n, err := readVarUint(r)
	if err != nil || n > uint64(max) || n > uint64(r.Len()) {
		return nil, errOTS
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return nil, errOTS
	}
	return p, nil
}

// PendingAttestation is a calendar's promise for the message it is attached to.
func PendingAttestation(uri string) Attestation {
	var b bytes.Buffer
	writeVarBytes(&b, []byte(uri))
	return Attestation{Tag: append([]byte(nil), tagPending...), Payload: b.Bytes()}
}
