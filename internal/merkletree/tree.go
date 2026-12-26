package merkletree

import (
"crypto/sha256"
"errors"
"fmt"
)

// Errors returned by the tree.
var (
ErrEmptyTree   = errors.New("merkletree: empty tree")
ErrInvalidProof = errors.New("merkletree: invalid proof")
ErrIndexOutOfRange = errors.New("merkletree: index out of range")
)

// Hash is a 32-byte Merkle hash.
type Hash [32]byte

// Tree is an append-only binary Merkle tree.
type Tree struct {
leaves []Hash
levels [][]Hash
}

// New creates an empty tree.
func New() *Tree { return &Tree{} }

// Append adds a leaf and returns its index.
func (t *Tree) Append(data []byte) int {
h := sha256.Sum256(data)
t.leaves = append(t.leaves, h)
t.rebuild()
return len(t.leaves) - 1
}

// AppendHash adds a pre-hashed leaf.
func (t *Tree) AppendHash(h Hash) int {
t.leaves = append(t.leaves, h)
t.rebuild()
return len(t.leaves) - 1
}

// Len returns the number of leaves.
func (t *Tree) Len() int { return len(t.leaves) }

// Root returns the Merkle root, or zero hash if empty.
func (t *Tree) Root() Hash {
if len(t.levels) == 0 || len(t.levels[len(t.levels)-1]) == 0 {
return Hash{}
}
return t.levels[len(t.levels)-1][0]
}

// Proof is a Merkle inclusion proof.
type Proof struct {
Leaf  Hash
Index int
Path  []Hash
Root  Hash
}

// Prove returns an inclusion proof for the leaf at index.
func (t *Tree) Prove(index int) (Proof, error) {
if index < 0 || index >= len(t.leaves) {
return Proof{}, fmt.Errorf("%w: %d", ErrIndexOutOfRange, index)
}
if len(t.leaves) == 0 {
return Proof{}, ErrEmptyTree
}
p := Proof{
Leaf:  t.leaves[index],
Index: index,
Root:  t.Root(),
}
idx := index
for level := 0; level < len(t.levels)-1; level++ {
siblings := t.levels[level]
var sib int
if idx%2 == 0 {
sib = idx + 1
} else {
sib = idx - 1
}
if sib < len(siblings) {
p.Path = append(p.Path, siblings[sib])
} else {
p.Path = append(p.Path, siblings[idx])
}
idx /= 2
}
return p, nil
}

// Verify checks a proof against an expected root.
func Verify(p Proof, root Hash) error {
if len(p.Path) == 0 && p.Leaf != root {
return ErrInvalidProof
}
h := p.Leaf
idx := p.Index
for _, sib := range p.Path {
var combined [64]byte
if idx%2 == 0 {
copy(combined[:32], h[:])
copy(combined[32:], sib[:])
} else {
copy(combined[:32], sib[:])
copy(combined[32:], h[:])
}
h = sha256.Sum256(combined[:])
idx /= 2
}
if h != root {
return ErrInvalidProof
}
return nil
}

func (t *Tree) rebuild() {
if len(t.leaves) == 0 {
t.levels = nil
return
}
levels := [][]Hash{append([]Hash(nil), t.leaves...)}
cur := levels[0]
for len(cur) > 1 {
var next []Hash
for i := 0; i < len(cur); i += 2 {
var combined [64]byte
copy(combined[:32], cur[i][:])
if i+1 < len(cur) {
copy(combined[32:], cur[i+1][:])
} else {
copy(combined[32:], cur[i][:])
}
next = append(next, sha256.Sum256(combined[:]))
}
levels = append(levels, next)
cur = next
}
t.levels = levels
}