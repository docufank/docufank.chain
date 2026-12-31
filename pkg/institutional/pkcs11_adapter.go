package institutional

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var (
	ErrPKCS11MechanismUnsupported = errors.New("required DOCUFANK HSM mechanism is unsupported")
	ErrPKCS11SessionUnavailable   = errors.New("PKCS11 session unavailable")
	ErrPKCS11ConcurrencyLimit     = errors.New("PKCS11 operation concurrency limit reached")
)

type PKCS11Mechanism string

const (
	// These are DOCUFANK mechanism profile identifiers, not standard PKCS#11
	// CKM_* constants. A vendor module must map them to an audited native
	// mechanism or reject them. Generic ECDSA is NOT a BIP340 substitute.
	PKCS11MechanismDOCUBIP340 PKCS11Mechanism = "DOCUFANK_BIP340_SECP256K1_V1"
	PKCS11MechanismDOCUBLSPOP PKCS11Mechanism = "DOCUFANK_BLS12381_G2_POP_SHA256_V1"
)

type PKCS11KeyTemplate struct {
	Label         string
	Algorithm     KeyAlgorithm
	Mechanism     PKCS11Mechanism
	Private       bool
	Sensitive     bool
	Extractable   bool
	SignEnabled   bool
	OperationID   string
	ParticipantID string
}

// PKCS11Session is the narrow vendor boundary. Implementations must map every
// operation to an authenticated PKCS#11 session and must never return private
// key material. GenerateKeyPair must be idempotent for Label+OperationID and
// reject a conflicting operation ID or template.
type PKCS11Session interface {
	Health(context.Context) error
	SupportsMechanism(context.Context, PKCS11Mechanism) (bool, error)
	GenerateKeyPair(context.Context, PKCS11KeyTemplate) ([]byte, error)
	SetSignEnabled(context.Context, string, KeyAlgorithm, bool) error
	PublicKey(context.Context, string, KeyAlgorithm) ([]byte, error)
	Sign(context.Context, string, KeyAlgorithm, PKCS11Mechanism, []byte) ([]byte, error)
	Close() error
}

type PKCS11SessionFactory interface {
	OpenSession(context.Context) (PKCS11Session, error)
}

// PKCS11HSMBackend adapts a vendor's PKCS#11 module to HSMBackend. It bounds
// concurrent sessions and per-operation duration. It has no software fallback.
type PKCS11HSMBackend struct {
	factory PKCS11SessionFactory
	slots   chan struct{}
	timeout time.Duration
}

func NewPKCS11HSMBackend(factory PKCS11SessionFactory, maxConcurrent int, operationTimeout time.Duration) (*PKCS11HSMBackend, error) {
	if factory == nil || maxConcurrent < 1 || maxConcurrent > 1024 ||
		operationTimeout < 100*time.Millisecond || operationTimeout > 2*time.Minute {
		return nil, ErrKeyOperationInput
	}
	return &PKCS11HSMBackend{
		factory: factory, slots: make(chan struct{}, maxConcurrent), timeout: operationTimeout,
	}, nil
}

func pkcs11MechanismFor(algorithm KeyAlgorithm) (PKCS11Mechanism, error) {
	switch algorithm {
	case KeyAlgorithmBIP340:
		return PKCS11MechanismDOCUBIP340, nil
	case KeyAlgorithmBLSPOP:
		return PKCS11MechanismDOCUBLSPOP, nil
	default:
		return "", ErrKeyValidation
	}
}

func pkcs11ObjectLabel(keyID string, algorithm KeyAlgorithm) string {
	digest := sha256.Sum256([]byte("DOCUFANK/PKCS11/OBJECT/V1\x00" + string(algorithm) + "\x00" + keyID))
	return "df-" + hex.EncodeToString(digest[:])
}

func (b *PKCS11HSMBackend) withSession(ctx context.Context, fn func(context.Context, PKCS11Session) error) (result error) {
	if b == nil || b.factory == nil || ctx == nil || fn == nil {
		return ErrPKCS11SessionUnavailable
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-ctx.Done():
		return ctx.Err()
	default:
		return ErrPKCS11ConcurrencyLimit
	}
	opCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	session, err := b.factory.OpenSession(opCtx)
	if err != nil || session == nil {
		return ErrPKCS11SessionUnavailable
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil && result == nil {
			result = ErrPKCS11SessionUnavailable
		}
	}()
	if err := opCtx.Err(); err != nil {
		return err
	}
	return fn(opCtx, session)
}

func (b *PKCS11HSMBackend) Health(ctx context.Context) error {
	err := b.withSession(ctx, func(opCtx context.Context, session PKCS11Session) error {
		if err := session.Health(opCtx); err != nil {
			return ErrHSMUnavailable
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHSMUnavailable, err)
	}
	return nil
}

func (b *PKCS11HSMBackend) GenerateKey(ctx context.Context, request HSMGenerateRequest) (HSMGeneratedKey, error) {
	if !validToken(request.ParticipantID, 64) || !validToken(request.KeyID, 128) ||
		!validToken(request.OperationID, 128) || !validKeyAlgorithm(request.Algorithm) {
		return HSMGeneratedKey{}, ErrKeyOperationInput
	}
	mechanism, _ := pkcs11MechanismFor(request.Algorithm)
	label := pkcs11ObjectLabel(request.KeyID, request.Algorithm)
	var publicKey []byte
	err := b.withSession(ctx, func(opCtx context.Context, session PKCS11Session) error {
		supported, err := session.SupportsMechanism(opCtx, mechanism)
		if err != nil || !supported {
			return ErrPKCS11MechanismUnsupported
		}
		publicKey, err = session.GenerateKeyPair(opCtx, PKCS11KeyTemplate{
			Label: label, Algorithm: request.Algorithm, Mechanism: mechanism,
			Private: true, Sensitive: true, Extractable: false,
			SignEnabled: request.Enabled, OperationID: request.OperationID,
			ParticipantID: request.ParticipantID,
		})
		if err != nil {
			return ErrHSMOperation
		}
		return nil
	})
	if err != nil {
		return HSMGeneratedKey{}, err
	}
	if len(publicKey) == 0 {
		return HSMGeneratedKey{}, ErrHSMKeyMismatch
	}
	return HSMGeneratedKey{KeyID: request.KeyID, Algorithm: request.Algorithm, PublicKey: append([]byte(nil), publicKey...)}, nil
}

func (b *PKCS11HSMBackend) SetKeyEnabled(ctx context.Context, keyID string, algorithm KeyAlgorithm, enabled bool) error {
	if !validToken(keyID, 128) {
		return ErrKeyOperationInput
	}
	return b.withSession(ctx, func(opCtx context.Context, session PKCS11Session) error {
		if err := session.SetSignEnabled(opCtx, pkcs11ObjectLabel(keyID, algorithm), algorithm, enabled); err != nil {
			return ErrHSMOperation
		}
		return nil
	})
}

func (b *PKCS11HSMBackend) PublicKey(ctx context.Context, keyID string, algorithm KeyAlgorithm) ([]byte, error) {
	if !validToken(keyID, 128) {
		return nil, ErrKeyOperationInput
	}
	var publicKey []byte
	err := b.withSession(ctx, func(opCtx context.Context, session PKCS11Session) error {
		var err error
		publicKey, err = session.PublicKey(opCtx, pkcs11ObjectLabel(keyID, algorithm), algorithm)
		if err != nil {
			return ErrHSMOperation
		}
		return nil
	})
	return append([]byte(nil), publicKey...), err
}

func (b *PKCS11HSMBackend) Sign(ctx context.Context, keyID string, algorithm KeyAlgorithm, message []byte) ([]byte, error) {
	if !validToken(keyID, 128) || len(message) == 0 || len(message) > 4096 {
		return nil, ErrKeyOperationInput
	}
	mechanism, err := pkcs11MechanismFor(algorithm)
	if err != nil {
		return nil, err
	}
	var signature []byte
	err = b.withSession(ctx, func(opCtx context.Context, session PKCS11Session) error {
		supported, err := session.SupportsMechanism(opCtx, mechanism)
		if err != nil || !supported {
			return ErrPKCS11MechanismUnsupported
		}
		signature, err = session.Sign(opCtx, pkcs11ObjectLabel(keyID, algorithm), algorithm, mechanism, append([]byte(nil), message...))
		if err != nil {
			return ErrHSMOperation
		}
		return nil
	})
	return append([]byte(nil), signature...), err
}

// Keep the adapter's semaphore safe under concurrent callers.
var _ HSMBackend = (*PKCS11HSMBackend)(nil)
