// Package bankingbridge defines the safety boundary between DOCUFANK and
// regulated payment rails. It intentionally contains no live BI connector or
// private-key implementation.
package bankingbridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type Rail string

const (
	RailBIFAST Rail = "BI-FAST"
	RailBIRTGS Rail = "BI-RTGS"
)

type Mode string

const (
	ModeDisabled   Mode = "disabled"
	ModeSandbox    Mode = "sandbox"
	ModeProduction Mode = "production"
)

type State string

const (
	StatePrepared  State = "prepared"
	StateAttested  State = "attested"
	StateSubmitted State = "submitted"
	StateAccepted  State = "accepted"
	StateSettled   State = "settled"
	StateRejected  State = "rejected"
	StateUnknown   State = "unknown"
)

// Config is fail-closed. Production requires documented participant approval,
// HSM-backed keys, dual control, and authenticated transport. These flags are
// declarations to validate deployment configuration, not proof of approval.
type Config struct {
	Mode                Mode
	ParticipantID       string
	ApprovalReference   string
	HSMRequired         bool
	DualControlRequired bool
	MutualTLSRequired   bool
	AllowLiveSubmission bool
}

func DefaultConfig() Config { return Config{Mode: ModeDisabled} }

func (c Config) Validate() error {
	switch c.Mode {
	case ModeDisabled:
		if c.AllowLiveSubmission {
			return errors.New("live submission cannot be enabled while bridge is disabled")
		}
		return nil
	case ModeSandbox:
		if c.AllowLiveSubmission {
			return errors.New("sandbox mode must not submit live payments")
		}
		return nil
	case ModeProduction:
		// No production rail connector is shipped in this release. Declared
		// approval flags are not evidence of BI/participant certification.
		return errors.New("production mode is locked: participant certification, regulator approval, independent audit, and a reviewed live connector are not implemented")
	default:
		return fmt.Errorf("unsupported banking bridge mode %q", c.Mode)
	}
}

// Instruction carries references and a commitment only. Account numbers,
// names, credentials, and customer-identifying data must remain in the
// participant's protected core-banking environment, never on-chain.
type Instruction struct {
	Version             uint32 `json:"version"`
	Rail                Rail   `json:"rail"`
	IdempotencyKey      string `json:"idempotency_key"`
	ParticipantID       string `json:"participant_id"`
	AmountMinor         int64  `json:"amount_minor"`
	Currency            string `json:"currency"`
	DebtorToken         string `json:"debtor_token"`
	CreditorToken       string `json:"creditor_token"`
	OffchainPayloadHash string `json:"offchain_payload_hash"`
	ExpiresAtUnix       int64  `json:"expires_at_unix"`
}

func (i Instruction) Validate() error {
	if i.Version != 1 || (i.Rail != RailBIFAST && i.Rail != RailBIRTGS) {
		return errors.New("unsupported instruction version or payment rail")
	}
	if i.IdempotencyKey == "" || len(i.IdempotencyKey) > 35 ||
		i.ParticipantID == "" || len(i.ParticipantID) > 64 ||
		i.DebtorToken == "" || len(i.DebtorToken) > 128 ||
		i.CreditorToken == "" || len(i.CreditorToken) > 128 {
		return errors.New("idempotency (max 35), participant (max 64), and party tokens (max 128) are required")
	}
	if i.AmountMinor <= 0 || i.Currency != "IDR" || i.ExpiresAtUnix <= 0 {
		return errors.New("amount, IDR currency, and expiry must be valid")
	}
	hash, err := hex.DecodeString(i.OffchainPayloadHash)
	if err != nil || len(hash) != sha256.Size {
		return errors.New("off-chain payload commitment must be a SHA-256 hex digest")
	}
	return nil
}

// Digest uses a versioned domain separator so a payment signature cannot be
// replayed as an ordinary DOCUFANK transaction or as a different rail message.
func (i Instruction) Digest() ([32]byte, error) {
	if err := i.Validate(); err != nil {
		return [32]byte{}, err
	}
	encoded, err := json.Marshal(i)
	if err != nil {
		return [32]byte{}, err
	}
	payload := append([]byte("DOCUFANK/BANKING-BRIDGE/V1\x00"), encoded...)
	return sha256.Sum256(payload), nil
}

type Signature struct {
	Scheme string `json:"scheme"`
	KeyID  string `json:"key_id"`
	Bytes  []byte `json:"bytes"`
}

type DualAttestation struct {
	Digest  string    `json:"digest"`
	Schnorr Signature `json:"schnorr"`
	BLS     Signature `json:"bls"`
}

// Signer and Verifier are adapters to independently reviewed implementations.
// Keep secret-key operations inside an HSM or approved signing service.
type SchnorrSigner interface {
	SignSchnorr(context.Context, [32]byte) (Signature, error)
}

type BLSSigner interface {
	SignBLS(context.Context, [32]byte) (Signature, error)
}

type SchnorrVerifier interface {
	VerifySchnorr([32]byte, Signature) error
}

type BLSVerifierAPI interface {
	VerifyBLS([32]byte, Signature) error
}

func CreateDualAttestation(ctx context.Context, i Instruction, schnorr SchnorrSigner, bls BLSSigner) (DualAttestation, error) {
	if schnorr == nil || bls == nil {
		return DualAttestation{}, errors.New("both Schnorr and BLS signers are required")
	}
	digest, err := i.Digest()
	if err != nil {
		return DualAttestation{}, err
	}
	sigS, err := schnorr.SignSchnorr(ctx, digest)
	if err != nil {
		return DualAttestation{}, fmt.Errorf("Schnorr attestation: %w", err)
	}
	sigB, err := bls.SignBLS(ctx, digest)
	if err != nil {
		return DualAttestation{}, fmt.Errorf("BLS attestation: %w", err)
	}
	if sigS.Scheme == "" || sigS.KeyID == "" || len(sigS.Bytes) == 0 ||
		sigB.Scheme == "" || sigB.KeyID == "" || len(sigB.Bytes) == 0 {
		return DualAttestation{}, errors.New("signers returned incomplete attestations")
	}
	return DualAttestation{Digest: hex.EncodeToString(digest[:]), Schnorr: sigS, BLS: sigB}, nil
}

func VerifyDualAttestation(i Instruction, a DualAttestation, schnorr SchnorrVerifier, bls BLSVerifierAPI) error {
	if schnorr == nil || bls == nil {
		return errors.New("both signature verifiers are required")
	}
	digest, err := i.Digest()
	if err != nil {
		return err
	}
	if a.Digest != hex.EncodeToString(digest[:]) {
		return errors.New("attestation digest does not match payment instruction")
	}
	if err := schnorr.VerifySchnorr(digest, a.Schnorr); err != nil {
		return fmt.Errorf("Schnorr verification failed: %w", err)
	}
	if err := bls.VerifyBLS(digest, a.BLS); err != nil {
		return fmt.Errorf("BLS verification failed: %w", err)
	}
	return nil
}

func ValidTransition(from, to State) bool {
	switch from {
	case StatePrepared:
		return to == StateAttested || to == StateRejected
	case StateAttested:
		return to == StateSubmitted || to == StateRejected
	case StateSubmitted:
		return to == StateAccepted || to == StateRejected || to == StateUnknown
	case StateAccepted:
		return to == StateSettled || to == StateRejected || to == StateUnknown
	case StateUnknown:
		return to == StateAccepted || to == StateSettled || to == StateRejected
	default:
		return false
	}
}

// RailAdapter is implemented only by a participant-approved connector.
// A blockchain confirmation is never equivalent to bank settlement.
type RailAdapter interface {
	Submit(context.Context, Instruction, DualAttestation) (string, error)
	QueryStatus(context.Context, string) (State, error)
}
