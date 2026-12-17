// Package anchor writes FarmExc's own proofs (escrow audit chains, shipment passports) to a public
// blockchain at no cost, through the free OpenTimestamps calendars, and serves the proofs so anyone
// can check them without trusting FarmExc.
//
// Every run collects the current digests ("leaves": an escrow's latest audit-chain hash, a
// passport's SHA-256), builds one Merkle tree over them and stamps only the root. The calendars
// aggregate many roots into one Bitcoin transaction a few hours later; the upgraded proof then
// links the root to a Bitcoin block. A leaf's proof is its Merkle path to the root plus the
// root's OpenTimestamps proof (.ots), which any OpenTimestamps verifier checks.
//
// Nothing here moves money or creates tokens; the calendars charge nothing.
package anchor

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// Leaf kinds.
const (
	KindEscrow   = "escrow"   // a deal escrow's latest audit-chain hash (package escrow)
	KindPassport = "passport" // a shipment passport's SHA-256 (package rescue)
)

// Kinds lists the leaf kinds a proof may be asked for.
var Kinds = []string{KindEscrow, KindPassport}

// Leaf is one digest to anchor. Digest is 64 lowercase hex characters.
type Leaf struct {
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
}

// Hash is the leaf's position in the tree: SHA-256 of 0x00 || "kind|ref|digest" (the 0x00 prefix
// keeps a leaf from ever equalling an inner node).
func (l Leaf) Hash() [32]byte {
	return sha256.Sum256(append([]byte{0}, l.Kind+"|"+l.Ref+"|"+l.Digest...))
}

func (l Leaf) valid() error {
	if l.Kind == "" || l.Ref == "" || len(l.Ref) > 120 {
		return errors.New("anchor: leaf needs a kind and a ref of at most 120 bytes")
	}
	if b, err := hex.DecodeString(l.Digest); err != nil || len(b) != 32 || hex.EncodeToString(b) != l.Digest {
		return fmt.Errorf("anchor: leaf %s/%s digest must be 64 lowercase hex characters", l.Kind, l.Ref)
	}
	return nil
}

func node(l, r [32]byte) [32]byte {
	b := make([]byte, 0, 65)
	b = append(append(append(b, 1), l[:]...), r[:]...)
	return sha256.Sum256(b)
}

// Step is one sibling on a Merkle path. Side "L": the sibling is on the left (hash = node(sib, x));
// "R": on the right (hash = node(x, sib)).
type Step struct {
	Side string `json:"side"`
	Hash string `json:"hash"`
}

// Tree builds the Merkle root of hashes and the path of leaf i (i < 0: no path). A level with an
// odd count carries its last hash up unchanged.
func Tree(hashes [][32]byte, i int) ([32]byte, []Step) {
	if len(hashes) == 0 {
		return [32]byte{}, nil
	}
	level := append([][32]byte(nil), hashes...)
	var path []Step
	for len(level) > 1 {
		next := make([][32]byte, 0, (len(level)+1)/2)
		for j := 0; j < len(level); j += 2 {
			if j+1 == len(level) {
				next = append(next, level[j])
				continue
			}
			if i == j {
				path = append(path, Step{Side: "R", Hash: hex.EncodeToString(level[j+1][:])})
			} else if i == j+1 {
				path = append(path, Step{Side: "L", Hash: hex.EncodeToString(level[j][:])})
			}
			next = append(next, node(level[j], level[j+1]))
		}
		if i >= 0 {
			i /= 2
		}
		level = next
	}
	return level[0], path
}

// Climb applies a Merkle path to a leaf hash and returns the root it reaches.
func Climb(leaf [32]byte, path []Step) ([32]byte, error) {
	h := leaf
	for _, s := range path {
		b, err := hex.DecodeString(s.Hash)
		if err != nil || len(b) != 32 {
			return h, errors.New("anchor: bad path hash")
		}
		var sib [32]byte
		copy(sib[:], b)
		switch s.Side {
		case "L":
			h = node(sib, h)
		case "R":
			h = node(h, sib)
		default:
			return h, errors.New("anchor: bad path side")
		}
	}
	return h, nil
}
