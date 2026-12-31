// Package institutional provides a public, bank-agnostic integration SDK.
//
// The first release intentionally exposes sandbox-only submission. It does
// not contain a production transport, credential store, private-key store, or
// network endpoint. Institution-owned signing systems must implement Verifier
// and keep private keys inside their approved HSM or signing service.
package institutional

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const SDKVersion uint32 = 1

var (
	ErrProductionUnavailable = errors.New("institutional SDK production transport is not available")
	ErrInvalidRequest        = errors.New("invalid institutional payment request")
	ErrInvalidEvidence       = errors.New("invalid payment attestation evidence")
	ErrVerificationFailed    = errors.New("payment attestation verification failed")
)

type Rail string

const (
	RailBIFAST Rail = "BI-FAST"
	RailBIRTGS Rail = "BI-RTGS"
	RailISO20022 Rail = "ISO-20022"
)

type Status string

const (
	StatusAccepted Status = "accepted"
	StatusRejected Status = "rejected"
	StatusUnknown  Status = "unknown"
	StatusSettled  Status = "settled"
)

// PaymentRequest contains opaque party references, never account numbers,
// customer names, credentials, or other directly identifying information.
type PaymentRequest struct {
	Version        uint32    `json:"version"`
	Rail           Rail      `json:"rail"`
	IdempotencyKey string    `json:"idempotency_key"`
	ParticipantID  string    `json:"participant_id"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	DebtorToken    string    `json:"debtor_token"`
	CreditorToken  string    `json:"creditor_token"`
	PayloadSHA256  string    `json:"payload_sha256"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// AttestationEvidence carries signatures, not private key material. Signature
// verification and participant/key-policy checks remain the Verifier's duty.
type AttestationEvidence struct {
	DigestHex       string `json:"digest_sha256"`
	SchnorrKeyID    string `json:"schnorr_key_id"`
	SchnorrSig      []byte `json:"schnorr_signature"`
	BLSKeyID        string `json:"bls_key_id"`
	BLSSig          []byte `json:"bls_signature"`
}

type Result struct {
	Reference string `json:"reference"`
	Status    Status `json:"status"`
}

// Verifier must validate both signatures, participant/key binding, key
// activation/revocation state, and any required institutional authorization.
type Verifier interface {
	Verify(context.Context, PaymentRequest, [32]byte, AttestationEvidence) error
}

// SandboxTransport is the only transport accepted by this SDK release.
// Implementations must target an isolated simulator or official sandbox only.
type SandboxTransport interface {
	SubmitSandbox(context.Context, PaymentRequest, AttestationEvidence) (Result, error)
}

type Client struct {
	verifier  Verifier
	transport SandboxTransport
	now       func() time.Time
}

func NewSandboxClient(verifier Verifier, transport SandboxTransport) (*Client, error) {
	if verifier == nil || transport == nil {
		return nil, errors.New("sandbox client requires both a verifier and sandbox transport")
	}
	return &Client{verifier: verifier, transport: transport, now: time.Now}, nil
}

// NewProductionClient is deliberately unavailable. A production transport
// must not be introduced until participant approval, certification, external
// security review, operational controls, and regulator requirements are met.
func NewProductionClient() (*Client, error) {
	return nil, ErrProductionUnavailable
}

func (r PaymentRequest) Validate(now time.Time) error {
	if r.Version != SDKVersion {
		return fmt.Errorf("%w: unsupported version", ErrInvalidRequest)
	}
	if r.Rail != RailBIFAST && r.Rail != RailBIRTGS && r.Rail != RailISO20022 {
		return fmt.Errorf("%w: unsupported rail", ErrInvalidRequest)
	}
	if !validToken(r.IdempotencyKey, 35) || !validToken(r.ParticipantID, 64) ||
		!validToken(r.DebtorToken, 128) || !validToken(r.CreditorToken, 128) {
		return fmt.Errorf("%w: invalid identifier or opaque party token", ErrInvalidRequest)
	}
	if r.AmountMinor <= 0 || len(r.Currency) != 3 || r.Currency != strings.ToUpper(r.Currency) {
		return fmt.Errorf("%w: amount must be positive and currency a three-letter uppercase code", ErrInvalidRequest)
	}
	payload, err := hex.DecodeString(r.PayloadSHA256)
	if err != nil || len(payload) != sha256.Size {
		return fmt.Errorf("%w: payload commitment must be a SHA-256 hex digest", ErrInvalidRequest)
	}
	if r.ExpiresAt.IsZero() || !r.ExpiresAt.After(now) {
		return fmt.Errorf("%w: request is expired or has no expiry", ErrInvalidRequest)
	}
	return nil
}

func validToken(value string, max int) bool {
	if value == "" || len(value) > max {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

// Digest uses a versioned domain separator and length-prefixed fields. It
// avoids relying on map ordering or a generic JSON canonicalization scheme.
func (r PaymentRequest) Digest() ([32]byte, error) {
	if err := r.Validate(time.Time{}); err != nil && !errors.Is(err, ErrInvalidRequest) {
		return [32]byte{}, err
	}
	if r.Version != SDKVersion || (r.Rail != RailBIFAST && r.Rail != RailBIRTGS && r.Rail != RailISO20022) ||
		!validToken(r.IdempotencyKey, 35) || !validToken(r.ParticipantID, 64) ||
		!validToken(r.DebtorToken, 128) || !validToken(r.CreditorToken, 128) ||
		r.AmountMinor <= 0 || len(r.Currency) != 3 || r.Currency != strings.ToUpper(r.Currency) {
		return [32]byte{}, ErrInvalidRequest
	}
	payload, err := hex.DecodeString(r.PayloadSHA256)
	if err != nil || len(payload) != sha256.Size || r.ExpiresAt.IsZero() {
		return [32]byte{}, ErrInvalidRequest
	}

	buf := make([]byte, 0, 512)
	buf = append(buf, []byte("DOCUFANK/INSTITUTIONAL-SDK/V1\x00")...)
	buf = appendString(buf, string(r.Rail))
	buf = appendString(buf, r.IdempotencyKey)
	buf = appendString(buf, r.ParticipantID)
	var amount [8]byte
	binary.BigEndian.PutUint64(amount[:], uint64(r.AmountMinor))
	buf = append(buf, amount[:]...)
	buf = appendString(buf, r.Currency)
	buf = appendString(buf, r.DebtorToken)
	buf = appendString(buf, r.CreditorToken)
	buf = append(buf, payload...)
	var expiry [8]byte
	binary.BigEndian.PutUint64(expiry[:], uint64(r.ExpiresAt.UTC().Unix()))
	buf = append(buf, expiry[:]...)
	return sha256.Sum256(buf), nil
}

func appendString(dst []byte, value string) []byte {
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(value)))
	dst = append(dst, length[:]...)
	return append(dst, value...)
}

func (e AttestationEvidence) Validate(digest [32]byte) error {
	if e.DigestHex != hex.EncodeToString(digest[:]) ||
		!validToken(e.SchnorrKeyID, 128) || !validToken(e.BLSKeyID, 128) ||
		e.SchnorrKeyID == e.BLSKeyID || len(e.SchnorrSig) != 64 || len(e.BLSSig) != 96 {
		return ErrInvalidEvidence
	}
	return nil
}

func (c *Client) Submit(ctx context.Context, request PaymentRequest, evidence AttestationEvidence) (Result, error) {
	if c == nil || c.verifier == nil || c.transport == nil {
		return Result{}, errors.New("institutional SDK client is not initialized")
	}
	if ctx == nil {
		return Result{}, errors.New("context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := request.Validate(c.now()); err != nil {
		return Result{}, err
	}
	digest, err := request.Digest()
	if err != nil {
		return Result{}, err
	}
	if err := evidence.Validate(digest); err != nil {
		return Result{}, err
	}
	if err := c.verifier.Verify(ctx, request, digest, evidence); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrVerificationFailed, err)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	result, err := c.transport.SubmitSandbox(ctx, request, evidence)
	if err != nil {
		return Result{}, err
	}
	if result.Reference == "" || (result.Status != StatusAccepted &&
		result.Status != StatusRejected && result.Status != StatusUnknown &&
		result.Status != StatusSettled) {
		return Result{}, errors.New("sandbox transport returned an invalid result")
	}
	return result, nil
}
