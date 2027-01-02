package institutional

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

func signedRegistry(t *testing.T, private ed25519.PrivateKey, version uint64) SignedParticipantRegistry {
	t.Helper()
	now := time.Now().UTC()
	payload := ParticipantRegistryPayload{
		Version: version, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Hour),
		Participants: []ParticipantRecord{{
			ParticipantID: "bank-a", TrustDomain: "bank-a.example",
			Status: ParticipantActive, Environment: ParticipantSandbox,
			AllowedRails:        []Rail{RailBIFAST, RailBIRTGS},
			SupportedCurrencies: []string{"IDR", "USD"},
			CertificateSHA256:   []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		}},
	}
	message, err := registrySigningBytes(payload)
	if err != nil {
		t.Fatal(err)
	}
	return SignedParticipantRegistry{Payload: payload, KeyID: "registry-2026", Signature: ed25519.Sign(private, message)}
}

func TestParticipantRegistryVerifiesAndAuthorizesExactScope(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewParticipantRegistry(map[string]ed25519.PublicKey{"registry-2026": public})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Apply(signedRegistry(t, private, 1)); err != nil {
		t.Fatal(err)
	}

	record, err := registry.Authorize("bank-a", RailBIFAST, "IDR", ParticipantSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if record.ParticipantID != "bank-a" {
		t.Fatalf("unexpected participant: %s", record.ParticipantID)
	}

	for _, tc := range []struct {
		rail     Rail
		currency string
		env      ParticipantEnvironment
	}{
		{RailOther, "USD", ParticipantSandbox},
		{RailBIFAST, "EUR", ParticipantSandbox},
		{RailBIFAST, "IDR", ParticipantProd},
	} {
		if _, err := registry.Authorize("bank-a", tc.rail, tc.currency, tc.env); !errors.Is(err, ErrParticipantDenied) {
			t.Fatalf("expected exact-scope denial, got %v", err)
		}
	}
}

func TestParticipantRegistryRejectsTamperingAndRollback(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewParticipantRegistry(map[string]ed25519.PublicKey{"registry-2026": public})
	if err != nil {
		t.Fatal(err)
	}
	first := signedRegistry(t, private, 2)
	if err := registry.Apply(first); err != nil {
		t.Fatal(err)
	}

	tampered := signedRegistry(t, private, 3)
	tampered.Payload.Participants[0].Status = ParticipantRevoked
	if err := registry.Apply(tampered); !errors.Is(err, ErrRegistrySignature) {
		t.Fatalf("expected signature failure, got %v", err)
	}
	if err := registry.Apply(first); !errors.Is(err, ErrRegistryVersion) {
		t.Fatalf("expected rollback rejection, got %v", err)
	}
}

func TestParticipantRegistryRejectsUnsortedAndExpiredSnapshots(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewParticipantRegistry(map[string]ed25519.PublicKey{"registry-2026": public})
	if err != nil {
		t.Fatal(err)
	}

	invalid := signedRegistry(t, private, 1)
	invalid.Payload.Participants[0].SupportedCurrencies = []string{"USD", "IDR"}
	message, _ := registrySigningBytes(invalid.Payload)
	invalid.Signature = ed25519.Sign(private, message)
	if err := registry.Apply(invalid); err == nil {
		t.Fatal("expected unsorted currency list rejection")
	}

	expired := signedRegistry(t, private, 1)
	expired.Payload.ExpiresAt = time.Now().Add(-time.Minute)
	message, _ = registrySigningBytes(expired.Payload)
	expired.Signature = ed25519.Sign(private, message)
	if err := registry.Apply(expired); !errors.Is(err, ErrRegistryExpired) {
		t.Fatalf("expected expired snapshot rejection, got %v", err)
	}
}
