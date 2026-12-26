package healthsecurity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func TestDeviceRegistryAuthenticatesAndRejectsReplay(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry := NewDeviceRegistry(time.Minute)
	registry.now = func() time.Time { return now }
	if err := registry.Register(DeviceIdentity{TenantRef: "tenant-a", DeviceRef: "device-a", PublicKey: pub}); err != nil {
		t.Fatal(err)
	}
	proof := DeviceTelemetryProof{TenantRef: "tenant-a", DeviceRef: "device-a", Sequence: 1, ObservedAt: now, PayloadDigest: func() []byte { s := sha256.Sum256([]byte("synthetic telemetry")); return s[:] }()}
	proof.Signature = ed25519.Sign(private, telemetrySigningBytes(proof))
	if err := registry.VerifyTelemetry(proof); err != nil {
		t.Fatal(err)
	}
	if err := registry.VerifyTelemetry(proof); !errors.Is(err, ErrReplay) {
		t.Fatalf("expected replay rejection, got %v", err)
	}
}

func TestDeviceRegistryTenantIsolationAndRevocation(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	registry := NewDeviceRegistry(time.Minute)
	if err := registry.Register(DeviceIdentity{TenantRef: "tenant-a", DeviceRef: "device-a", PublicKey: pub}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Revoke("tenant-b", "device-a"); !errors.Is(err, ErrDeviceUnknown) {
		t.Fatalf("cross-tenant revoke should fail: %v", err)
	}
	if err := registry.Revoke("tenant-a", "device-a"); err != nil {
		t.Fatal(err)
	}
	proof := DeviceTelemetryProof{TenantRef: "tenant-a", DeviceRef: "device-a", Sequence: 1, ObservedAt: time.Now(), PayloadDigest: make([]byte, 32), Signature: make([]byte, ed25519.SignatureSize)}
	if err := registry.VerifyTelemetry(proof); !errors.Is(err, ErrDeviceRevoked) {
		t.Fatalf("expected revoked device, got %v", err)
	}
}
