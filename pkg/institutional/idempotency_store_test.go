package institutional

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDurableIdempotencyReserveAndRecover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "idempotency.json")
	store, err := OpenDurableIdempotencyStore(path)
	if err != nil {
		t.Fatal(err)
	}
	record := IdempotencyRecord{
		ParticipantID:  "participant-a",
		IdempotencyKey: "payment-0001",
		DigestHex:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rail:           RailBIFAST,
	}
	first, created, err := store.Reserve(record)
	if err != nil || !created {
		t.Fatalf("reserve: created=%v err=%v", created, err)
	}
	second, created, err := store.Reserve(record)
	if err != nil || created || second.DigestHex != first.DigestHex {
		t.Fatalf("idempotent reserve: %+v created=%v err=%v", second, created, err)
	}
	if _, _, err := store.Reserve(IdempotencyRecord{
		ParticipantID:  record.ParticipantID,
		IdempotencyKey: record.IdempotencyKey,
		DigestHex:      "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Rail:           RailBIFAST,
	}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected key conflict, got %v", err)
	}

	reopened, err := OpenDurableIdempotencyStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get(record.ParticipantID, record.IdempotencyKey)
	if err != nil || got.DigestHex != record.DigestHex {
		t.Fatalf("recovery failed: %+v err=%v", got, err)
	}
}

func TestDurableIdempotencyOutcomeBinding(t *testing.T) {
	store, err := OpenDurableIdempotencyStore(filepath.Join(t.TempDir(), "idempotency.json"))
	if err != nil {
		t.Fatal(err)
	}
	record := IdempotencyRecord{
		ParticipantID:  "participant-a",
		IdempotencyKey: "payment-0002",
		DigestHex:      "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		Rail:           RailBIRTGS,
	}
	if _, _, err := store.Reserve(record); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateOutcome(record.ParticipantID, record.IdempotencyKey,
		record.DigestHex, "ref-001", StatusSettled); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateOutcome(record.ParticipantID, record.IdempotencyKey,
		record.DigestHex, "ref-002", StatusAccepted); err == nil {
		t.Fatal("terminal status was overwritten")
	}
	if _, err := store.UpdateOutcome(record.ParticipantID, record.IdempotencyKey,
		"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", "ref-003", StatusAccepted); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected digest conflict, got %v", err)
	}
}

func TestDurableIdempotencyRejectsCorruptSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idempotency.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"records":[],"checksum_sha256":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDurableIdempotencyStore(path); err == nil {
		t.Fatal("expected corrupt checksum rejection")
	}
}
