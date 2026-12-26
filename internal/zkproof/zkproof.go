package zkproof

import (
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
)

var (
	ErrInvalidProof = errors.New("zkproof: invalid proof")
	ErrInvalidKey   = errors.New("zkproof: invalid key")
)

var curve = elliptic.P256()

// KeyPair is a Schnorr key pair.
type KeyPair struct {
	Secret           *big.Int // x
	PublicX, PublicY *big.Int // Y = x*G
}

// NewKeyPair generates a fresh key pair.
func NewKeyPair() (*KeyPair, error) {
	priv, x, y, err := elliptic.GenerateKey(curve, rand.Reader)
	if err != nil {
		return nil, err
	}
	return &KeyPair{
		Secret:  new(big.Int).SetBytes(priv),
		PublicX: x,
		PublicY: y,
	}, nil
}

// Proof is a Schnorr proof of knowledge.
type Proof struct {
	CommitX, CommitY *big.Int // R = k*G
	Response         *big.Int // s = k + c*x mod n
}

// Prove generates a proof of knowledge of kp.Secret.
func Prove(kp *KeyPair) (Proof, error) {
	if kp == nil || kp.Secret == nil || kp.PublicX == nil || kp.PublicY == nil {
		return Proof{}, ErrInvalidKey
	}
	n := curve.Params().N
	k, err := rand.Int(rand.Reader, n)
	if err != nil {
		return Proof{}, err
	}
	rx, ry := curve.ScalarBaseMult(k.Bytes())
	c := challenge(rx, ry, kp.PublicX, kp.PublicY)
	s := new(big.Int).Mul(c, kp.Secret)
	s.Add(s, k)
	s.Mod(s, n)
	return Proof{CommitX: rx, CommitY: ry, Response: s}, nil
}

// Verify checks a proof against a public key.
func Verify(proof Proof, pubX, pubY *big.Int) error {
	if proof.CommitX == nil || proof.CommitY == nil || proof.Response == nil {
		return ErrInvalidProof
	}
	if pubX == nil || pubY == nil {
		return ErrInvalidKey
	}
	n := curve.Params().N
	if proof.Response.Sign() < 0 || proof.Response.Cmp(n) >= 0 {
		return ErrInvalidProof
	}
	// Check that the commitment point is on the curve.
	if !curve.IsOnCurve(proof.CommitX, proof.CommitY) {
		return ErrInvalidProof
	}
	if !curve.IsOnCurve(pubX, pubY) {
		return ErrInvalidKey
	}
	c := challenge(proof.CommitX, proof.CommitY, pubX, pubY)
	// Recompute R' = s*G - c*Y
	sx, sy := curve.ScalarBaseMult(proof.Response.Bytes())
	cx, cy := curve.ScalarMult(pubX, pubY, c.Bytes())
	negCy := new(big.Int).Sub(curve.Params().P, cy)
	negCy.Mod(negCy, curve.Params().P)
	rx, ry := curve.Add(sx, sy, cx, negCy)
	if rx.Cmp(proof.CommitX) != 0 || ry.Cmp(proof.CommitY) != 0 {
		return ErrInvalidProof
	}
	return nil
}

func challenge(rx, ry, pubX, pubY *big.Int) *big.Int {
	h := sha256.New()
	h.Write([]byte("zkproof-schnorr-v1"))
	h.Write(rx.Bytes())
	h.Write(ry.Bytes())
	h.Write(pubX.Bytes())
	h.Write(pubY.Bytes())
	return new(big.Int).Mod(new(big.Int).SetBytes(h.Sum(nil)), curve.Params().N)
}
