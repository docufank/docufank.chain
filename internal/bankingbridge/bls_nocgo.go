//go:build !cgo

package bankingbridge

import (
	"context"
	"errors"
)

const (
	BLSProfile      = "draft-irtf-cfrg-bls-signature-06"
	BLSSignatureDST = "BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_"
	BLSPopDST       = "BLS_POP_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_"
)

type BLSVerifier struct {
	Keys *KeyRegistry
}

func (r *KeyRegistry) RegisterBLS(string, []byte, []byte) error {
	return errors.New("BLS12-381 requires CGO; enable CGO and install a supported C toolchain")
}

func (v BLSVerifier) VerifyBLS([32]byte, Signature) error {
	return errors.New("BLS12-381 requires CGO; enable CGO and install a supported C toolchain")
}

type HSMBLSSigner struct {
	Provider HSM
	KeyID    string
	Verifier BLSVerifier
}

func (s HSMBLSSigner) SignBLS(context.Context, [32]byte) (Signature, error) {
	return Signature{}, errors.New("BLS12-381 requires CGO; enable CGO and install a supported C toolchain")
}

func AggregateBLSSignatures([][]byte) ([]byte, error) {
	return nil, errors.New("BLS12-381 requires CGO; enable CGO and install a supported C toolchain")
}

func (v BLSVerifier) FastAggregateVerify([32]byte, []byte, []string) error {
	return errors.New("BLS12-381 requires CGO; enable CGO and install a supported C toolchain")
}
