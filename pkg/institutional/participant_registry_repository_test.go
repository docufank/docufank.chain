package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"sync"
	"testing"
)

type memoryParticipantRegistryRepository struct {
	mu       sync.Mutex
	snapshot SignedParticipantRegistry
	found    bool
}

func (m *memoryParticipantRegistryRepository) Load(ctx context.Context) (SignedParticipantRegistry, bool, error) {
	if err := ctx.Err(); err != nil {
		return SignedParticipantRegistry{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot, m.found, nil
}

func (m *memoryParticipantRegistryRepository) CompareAndSwap(ctx context.Context, expected uint64, next SignedParticipantRegistry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current := uint64(0)
	if m.found {
		current = m.snapshot.Payload.Version
	}
	if current != expected || next.Payload.Version <= expected {
		return ErrRegistryVersion
	}
	m.snapshot, m.found = next, true
	return nil
}

func TestRepositoryParticipantRegistryRestoresAndPersistsMonotonicSnapshots(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	repository := &memoryParticipantRegistryRepository{}
	keys := map[string]ed25519.PublicKey{"registry-2026": public}

	first, err := NewRepositoryParticipantRegistry(context.Background(), keys, repository)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := signedRegistry(t, private, 1)
	if err := first.ApplyContext(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}

	restarted, err := NewRepositoryParticipantRegistry(context.Background(), keys, repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Authorize("bank-a", RailBIFAST, "IDR", ParticipantSandbox); err != nil {
		t.Fatalf("restored registry did not authorize participant: %v", err)
	}

	if err := restarted.ApplyContext(context.Background(), signedRegistry(t, private, 2)); err != nil {
		t.Fatal(err)
	}
	if err := first.ApplyContext(context.Background(), signedRegistry(t, private, 3)); !errors.Is(err, ErrRegistryVersion) {
		t.Fatalf("stale registry writer should lose CAS: %v", err)
	}
}

func TestRepositoryParticipantRegistryRejectsUntrustedRestoredSnapshot(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	repository := &memoryParticipantRegistryRepository{}
	snapshot := signedRegistry(t, private, 1)
	snapshot.Payload.Participants[0].Status = ParticipantRevoked
	repository.snapshot, repository.found = snapshot, true

	_, err = NewRepositoryParticipantRegistry(
		context.Background(),
		map[string]ed25519.PublicKey{"registry-2026": public},
		repository,
	)
	if !errors.Is(err, ErrRegistrySignature) {
		t.Fatalf("expected untrusted restored snapshot rejection, got %v", err)
	}
}
