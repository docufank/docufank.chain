package healthsecurity

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrDeviceExists   = errors.New("healthsecurity: device already registered")
	ErrDeviceUnknown  = errors.New("healthsecurity: unknown device")
	ErrDeviceRevoked  = errors.New("healthsecurity: device revoked")
	ErrInvalidProof   = errors.New("healthsecurity: invalid device telemetry proof")
	ErrReplay         = errors.New("healthsecurity: telemetry sequence replayed or out of order")
)

type DeviceIdentity struct {
	TenantRef string
	DeviceRef string
	PublicKey ed25519.PublicKey
}

type DeviceTelemetryProof struct {
	TenantRef    string
	DeviceRef    string
	Sequence     uint64
	ObservedAt   time.Time
	PayloadDigest []byte
	Signature    []byte
}

type deviceRecord struct {
	publicKey ed25519.PublicKey
	revoked   bool
	lastSeq   uint64
}

type DeviceRegistry struct {
	mu       sync.Mutex
	devices  map[actorKey]*deviceRecord
	maxSkew  time.Duration
	now      func() time.Time
}

func NewDeviceRegistry(maxClockSkew time.Duration) *DeviceRegistry {
	if maxClockSkew <= 0 {
		maxClockSkew = 2 * time.Minute
	}
	return &DeviceRegistry{
		devices: make(map[actorKey]*deviceRecord),
		maxSkew: maxClockSkew,
		now: time.Now,
	}
}

// Register binds an institution-scoped opaque device reference to an Ed25519
// public key. Device serial numbers and network addresses must not be used as
// DeviceRef; the caller must supply a pseudonymous reference.
func (r *DeviceRegistry) Register(identity DeviceIdentity) error {
	if r == nil || !validOpaqueRef(identity.TenantRef) || !validOpaqueRef(identity.DeviceRef) || len(identity.PublicKey) != ed25519.PublicKeySize {
		return ErrInvalidProof
	}
	key := actorKey{tenant: identity.TenantRef, actor: identity.DeviceRef}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.devices[key]; exists {
		return ErrDeviceExists
	}
	r.devices[key] = &deviceRecord{publicKey: append(ed25519.PublicKey(nil), identity.PublicKey...)}
	return nil
}

// VerifyTelemetry authenticates metadata and rejects stale/replayed sequence
// numbers. PayloadDigest must be a SHA-256 digest computed by the institution;
// raw telemetry and clinical payloads are never accepted by this API.
func (r *DeviceRegistry) VerifyTelemetry(proof DeviceTelemetryProof) error {
	if r == nil || !validOpaqueRef(proof.TenantRef) || !validOpaqueRef(proof.DeviceRef) ||
		proof.Sequence == 0 || proof.ObservedAt.IsZero() ||
		len(proof.PayloadDigest) != sha256.Size || len(proof.Signature) != ed25519.SignatureSize {
		return ErrInvalidProof
	}
	now := r.now().UTC()
	observed := proof.ObservedAt.UTC()
	if observed.Before(now.Add(-r.maxSkew)) || observed.After(now.Add(r.maxSkew)) {
		return fmt.Errorf("%w: timestamp outside allowed clock skew", ErrInvalidProof)
	}
	key := actorKey{tenant: proof.TenantRef, actor: proof.DeviceRef}
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.devices[key]
	if !ok {
		return ErrDeviceUnknown
	}
	if record.revoked {
		return ErrDeviceRevoked
	}
	if proof.Sequence <= record.lastSeq {
		return ErrReplay
	}
	message := telemetrySigningBytes(proof)
	if !ed25519.Verify(record.publicKey, message, proof.Signature) {
		return ErrInvalidProof
	}
	record.lastSeq = proof.Sequence
	return nil
}

func (r *DeviceRegistry) Revoke(tenantRef, deviceRef string) error {
	if r == nil || !validOpaqueRef(tenantRef) || !validOpaqueRef(deviceRef) {
		return ErrDeviceUnknown
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.devices[actorKey{tenant: tenantRef, actor: deviceRef}]
	if !ok {
		return ErrDeviceUnknown
	}
	record.revoked = true
	return nil
}

func telemetrySigningBytes(proof DeviceTelemetryProof) []byte {
	fields := [][]byte{
		[]byte("docufank-health-device-telemetry-v1"),
		[]byte(proof.TenantRef),
		[]byte(proof.DeviceRef),
		proof.PayloadDigest,
		[]byte(proof.ObservedAt.UTC().Format(time.RFC3339Nano)),
	}
	out := make([]byte, 8)
	binary.BigEndian.PutUint64(out, proof.Sequence)
	for _, field := range fields {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(field)))
		out = append(out, size[:]...)
		out = append(out, field...)
	}
	return append([]byte(nil), append(out[:8], out[8:]...)...)
}
