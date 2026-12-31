package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrRegistrySignature = errors.New("participant registry signature invalid")
	ErrRegistryVersion   = errors.New("participant registry version is not monotonic")
	ErrRegistryExpired   = errors.New("participant registry snapshot expired")
	ErrParticipantAbsent = errors.New("participant not found in registry")
	ErrParticipantDenied = errors.New("participant is not authorized for requested rail, currency or environment")
)

type ParticipantStatus string

const (
	ParticipantActive    ParticipantStatus = "active"
	ParticipantSuspended ParticipantStatus = "suspended"
	ParticipantRevoked   ParticipantStatus = "revoked"
)

type ParticipantEnvironment string

const (
	ParticipantSandbox ParticipantEnvironment = "sandbox"
	ParticipantTest    ParticipantEnvironment = "test"
	ParticipantProd    ParticipantEnvironment = "production"
)

// ParticipantRecord is public trust metadata only. It must never contain
// endpoint credentials, private keys, account numbers or customer PII.
type ParticipantRecord struct {
	ParticipantID       string                 `json:"participant_id"`
	TrustDomain         string                 `json:"trust_domain"`
	Status              ParticipantStatus      `json:"status"`
	Environment         ParticipantEnvironment `json:"environment"`
	AllowedRails        []Rail                 `json:"allowed_rails"`
	SupportedCurrencies []string               `json:"supported_currencies"`
	CertificateSHA256   []string               `json:"certificate_sha256"`
}

type ParticipantRegistryPayload struct {
	Version      uint64              `json:"version"`
	IssuedAt     time.Time           `json:"issued_at"`
	ExpiresAt    time.Time           `json:"expires_at"`
	Participants []ParticipantRecord `json:"participants"`
}

type SignedParticipantRegistry struct {
	Payload   ParticipantRegistryPayload `json:"payload"`
	KeyID     string                     `json:"key_id"`
	Signature []byte                     `json:"signature"`
}

type ParticipantRegistry struct {
	mu         sync.RWMutex
	keys       map[string]ed25519.PublicKey
	payload    ParticipantRegistryPayload
	loaded     bool
	now        func() time.Time
	repository ParticipantRegistryRepository
}

func NewParticipantRegistry(trustKeys map[string]ed25519.PublicKey) (*ParticipantRegistry, error) {
	if len(trustKeys) == 0 {
		return nil, errors.New("participant registry requires at least one pinned signing key")
	}
	keys := make(map[string]ed25519.PublicKey, len(trustKeys))
	for id, key := range trustKeys {
		if !validToken(id, 128) || len(key) != ed25519.PublicKeySize {
			return nil, errors.New("invalid participant registry trust key")
		}
		keys[id] = append(ed25519.PublicKey(nil), key...)
	}
	return &ParticipantRegistry{keys: keys, now: time.Now}, nil
}

func registrySigningBytes(payload ParticipantRegistryPayload) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return append([]byte("DOCUFANK/PARTICIPANT-REGISTRY/V1\x00"), encoded...), nil
}

// Apply verifies the pinned signer, domain-separated signature, validity
// window, deterministic ordering and monotonic version before replacing the
// in-memory snapshot. Persistence/replication is delegated to the host service.
func (r *ParticipantRegistry) Apply(snapshot SignedParticipantRegistry) error {
	return r.ApplyContext(context.Background(), snapshot)
}

// ApplyContext verifies a signed snapshot and persists it with compare-and-swap
// before making it visible to readers. A failed durable commit leaves the
// in-memory view unchanged.
func (r *ParticipantRegistry) ApplyContext(ctx context.Context, snapshot SignedParticipantRegistry) error {
	if r == nil || ctx == nil || !validToken(snapshot.KeyID, 128) || len(snapshot.Signature) != ed25519.SignatureSize {
		return ErrRegistrySignature
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key, ok := r.keys[snapshot.KeyID]
	if !ok {
		return ErrRegistrySignature
	}
	now := r.now().UTC()
	p := snapshot.Payload
	if p.Version == 0 || p.IssuedAt.IsZero() || p.ExpiresAt.IsZero() ||
		!p.ExpiresAt.After(now) || p.IssuedAt.After(now.Add(2*time.Minute)) ||
		!p.ExpiresAt.After(p.IssuedAt) || p.ExpiresAt.Sub(p.IssuedAt) > 30*24*time.Hour {
		return ErrRegistryExpired
	}
	if r.loaded && p.Version <= r.payload.Version {
		return ErrRegistryVersion
	}
	if err := validateParticipantRecords(p.Participants); err != nil {
		return err
	}
	message, err := registrySigningBytes(p)
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, message, snapshot.Signature) {
		return ErrRegistrySignature
	}
	if r.repository != nil {
		expectedVersion := uint64(0)
		if r.loaded {
			expectedVersion = r.payload.Version
		}
		if err := r.repository.CompareAndSwap(ctx, expectedVersion, snapshot); err != nil {
			return err
		}
	}
	r.payload = cloneRegistryPayload(p)
	r.loaded = true
	return nil
}

func validateParticipantRecords(records []ParticipantRecord) error {
	if len(records) == 0 || len(records) > 10000 {
		return errors.New("participant registry record count outside allowed bounds")
	}
	previous := ""
	for i, record := range records {
		if !validToken(record.ParticipantID, 64) || !validToken(record.TrustDomain, 253) ||
			(record.Status != ParticipantActive && record.Status != ParticipantSuspended && record.Status != ParticipantRevoked) ||
			(record.Environment != ParticipantSandbox && record.Environment != ParticipantTest && record.Environment != ParticipantProd) {
			return fmt.Errorf("invalid participant registry record %d", i)
		}
		if i > 0 && record.ParticipantID <= previous {
			return errors.New("participant records must be unique and sorted by participant ID")
		}
		previous = record.ParticipantID
		if len(record.AllowedRails) == 0 || len(record.SupportedCurrencies) == 0 || len(record.CertificateSHA256) == 0 {
			return errors.New("participant record requires rails, currencies and certificate fingerprints")
		}
		if !sort.SliceIsSorted(record.AllowedRails, func(i, j int) bool { return record.AllowedRails[i] < record.AllowedRails[j] }) ||
			!sort.StringsAreSorted(record.SupportedCurrencies) || !sort.StringsAreSorted(record.CertificateSHA256) {
			return errors.New("participant attributes must be sorted")
		}
		for j, rail := range record.AllowedRails {
			if (rail != RailBIFAST && rail != RailBIRTGS && rail != RailOther) ||
				(j > 0 && record.AllowedRails[j-1] == rail) {
				return errors.New("unsupported or duplicate participant rail")
			}
		}
		for j, currency := range record.SupportedCurrencies {
			if len(currency) != 3 || currency != strings.ToUpper(currency) {
				return errors.New("currency must be an uppercase ISO 4217 alpha code")
			}
			for _, c := range currency {
				if c < 'A' || c > 'Z' {
					return errors.New("currency must be an uppercase ISO 4217 alpha code")
				}
			}
			if j > 0 && record.SupportedCurrencies[j-1] == currency {
				return errors.New("duplicate participant currency")
			}
		}
		for j, fingerprint := range record.CertificateSHA256 {
			if len(fingerprint) != 64 || fingerprint != strings.ToLower(fingerprint) {
				return errors.New("certificate fingerprint must be lowercase SHA-256 hex")
			}
			if _, err := hex.DecodeString(fingerprint); err != nil ||
				(j > 0 && record.CertificateSHA256[j-1] == fingerprint) {
				return errors.New("invalid or duplicate certificate fingerprint")
			}
		}
	}
	return nil
}

func (r *ParticipantRegistry) Authorize(participantID string, rail Rail, currency string, environment ParticipantEnvironment) (ParticipantRecord, error) {
	if r == nil || !validToken(participantID, 64) {
		return ParticipantRecord{}, ErrParticipantAbsent
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.loaded || !r.payload.ExpiresAt.After(r.now().UTC()) {
		return ParticipantRecord{}, ErrRegistryExpired
	}
	index := sort.Search(len(r.payload.Participants), func(i int) bool {
		return r.payload.Participants[i].ParticipantID >= participantID
	})
	if index == len(r.payload.Participants) || r.payload.Participants[index].ParticipantID != participantID {
		return ParticipantRecord{}, ErrParticipantAbsent
	}
	record := r.payload.Participants[index]
	if record.Status != ParticipantActive || record.Environment != environment ||
		!containsRail(record.AllowedRails, rail) || !containsString(record.SupportedCurrencies, currency) {
		return ParticipantRecord{}, ErrParticipantDenied
	}
	return cloneParticipantRecord(record), nil
}


 // AuthorizeRail is used for read-only status/reconciliation operations where
 // the original transaction's currency may no longer be in the participant's
 // current submission allowlist. It still enforces active status, rail and
 // environment; payment submission must use Authorize with an exact currency.
func (r *ParticipantRegistry) AuthorizeRail(participantID string, rail Rail, environment ParticipantEnvironment) (ParticipantRecord, error) {
	if r == nil || !validToken(participantID, 64) {
		return ParticipantRecord{}, ErrParticipantAbsent
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.loaded || !r.payload.ExpiresAt.After(r.now().UTC()) {
		return ParticipantRecord{}, ErrRegistryExpired
	}
	index := sort.Search(len(r.payload.Participants), func(i int) bool {
		return r.payload.Participants[i].ParticipantID >= participantID
	})
	if index == len(r.payload.Participants) || r.payload.Participants[index].ParticipantID != participantID {
		return ParticipantRecord{}, ErrParticipantAbsent
	}
	record := r.payload.Participants[index]
	if record.Status != ParticipantActive || record.Environment != environment || !containsRail(record.AllowedRails, rail) {
		return ParticipantRecord{}, ErrParticipantDenied
	}
	return cloneParticipantRecord(record), nil
}

func containsRail(values []Rail, target Rail) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func cloneRegistryPayload(p ParticipantRegistryPayload) ParticipantRegistryPayload {
	p.Participants = append([]ParticipantRecord(nil), p.Participants...)
	for i := range p.Participants {
		p.Participants[i] = cloneParticipantRecord(p.Participants[i])
	}
	return p
}

func cloneParticipantRecord(record ParticipantRecord) ParticipantRecord {
	record.AllowedRails = append([]Rail(nil), record.AllowedRails...)
	record.SupportedCurrencies = append([]string(nil), record.SupportedCurrencies...)
	record.CertificateSHA256 = append([]string(nil), record.CertificateSHA256...)
	return record
}

func ParticipantRegistryDigest(payload ParticipantRegistryPayload) ([32]byte, error) {
	message, err := registrySigningBytes(payload)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(message), nil
}
