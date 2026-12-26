package proofofexistence

import (
"crypto/ed25519"
"crypto/sha256"
"errors"
"fmt"
"time"

"github.com/docufank/docufank.chain/internal/merkletree"
)

var (
ErrInvalidCertificate = errors.New("proofofexistence: invalid certificate")
ErrBadSignature       = errors.New("proofofexistence: bad signature")
ErrRootMismatch       = errors.New("proofofexistence: merkle root mismatch")
)

// Certificate is a proof that a document existed at a point in time.
type Certificate struct {
DocumentHash [32]byte
MerkleRoot   merkletree.Hash
LeafIndex    int
Proof        merkletree.Proof
AnchoredAt   time.Time
Issuer       string
Signature    []byte
}

// Issuer is the party that anchors documents into a tree.
type Issuer struct {
Tree    *merkletree.Tree
privKey ed25519.PrivateKey
pubKey  ed25519.PublicKey
name    string
now     func() time.Time
}

// NewIssuer creates an Issuer with a fresh Merkle tree.
func NewIssuer(name string, privKey ed25519.PrivateKey) (*Issuer, error) {
if name == "" {
return nil, fmt.Errorf("%w: name required", ErrInvalidCertificate)
}
if len(privKey) != ed25519.PrivateKeySize {
return nil, fmt.Errorf("%w: invalid key", ErrInvalidCertificate)
}
return &Issuer{
Tree:    merkletree.New(),
privKey: append(ed25519.PrivateKey(nil), privKey...),
pubKey:  privKey.Public().(ed25519.PublicKey),
name:    name,
now:     time.Now,
}, nil
}

// Anchor records the document in the tree and produces a signed
// certificate. The certificate is valid as long as the issuer's
// Merkle root is trusted.
func (i *Issuer) Anchor(document []byte) (Certificate, error) {
h := sha256.Sum256(document)
idx := i.Tree.AppendHash(merkletree.Hash(h))
proof, err := i.Tree.Prove(idx)
if err != nil {
return Certificate{}, err
}
c := Certificate{
DocumentHash: h,
MerkleRoot:   i.Tree.Root(),
LeafIndex:    idx,
Proof:        proof,
AnchoredAt:   i.now().UTC(),
Issuer:       i.name,
}
c.Signature = ed25519.Sign(i.privKey, certSigningBytes(c))
return c, nil
}

// Verify checks the certificate's Merkle proof and signature.
func Verify(c Certificate, pubKey ed25519.PublicKey) error {
if c.DocumentHash == ([32]byte{}) || c.Issuer == "" {
return ErrInvalidCertificate
}
if !ed25519.Verify(pubKey, certSigningBytes(c), c.Signature) {
return ErrBadSignature
}
if c.Proof.Leaf != merkletree.Hash(c.DocumentHash) {
return ErrInvalidCertificate
}
if c.Proof.Root != c.MerkleRoot {
return ErrRootMismatch
}
if err := merkletree.Verify(c.Proof, c.MerkleRoot); err != nil {
return ErrInvalidCertificate
}
return nil
}

// VerifyDocument checks both the certificate and the document content.
func VerifyDocument(c Certificate, document []byte, pubKey ed25519.PublicKey) error {
if sha256.Sum256(document) != c.DocumentHash {
return ErrInvalidCertificate
}
return Verify(c, pubKey)
}

func certSigningBytes(c Certificate) []byte {
h := sha256.New()
h.Write(c.DocumentHash[:])
h.Write(c.MerkleRoot[:])
var idx [8]byte
for i := 0; i < 8; i++ {
idx[i] = byte(uint64(c.LeafIndex) >> (8 * (7 - i)))
}
h.Write(idx[:])
var ts [8]byte
t := uint64(c.AnchoredAt.UTC().UnixNano())
for i := 0; i < 8; i++ {
ts[i] = byte(t >> (8 * (7 - i)))
}
h.Write(ts[:])
h.Write([]byte(c.Issuer))
return h.Sum(nil)
}