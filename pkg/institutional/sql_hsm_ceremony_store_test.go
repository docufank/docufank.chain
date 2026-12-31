package institutional

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSQLHSMCeremonyStoreRoundTripValidation(t *testing.T) {
	created := time.Date(2026, 12, 31, 1, 2, 3, 0, time.UTC)
	ceremony := HSMKeyCeremony{
		ID: "ceremony-sql-01", ParticipantID: "bank-sql-01",
		Kind: HSMCeremonyProvision, KeyID: "key-sql-01",
		Algorithm: KeyAlgorithmBIP340, InitiatorID: "operator-init",
		ReasonCode: "new_key", PolicyVersion: 1,
		RequiredRoles: []string{"custodian", "security"},
		CreatedAt:     created, ExpiresAt: created.Add(time.Hour),
		State: HSMCeremonyDraft,
	}
	ceremony.DigestHex = ceremonyDigest(ceremony)
	encoded, err := encodeHSMCeremony(ceremony)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeHSMCeremony(encoded, ceremony.ID, ceremony.ParticipantID, string(ceremony.State))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.DigestHex != ceremony.DigestHex || decoded.ID != ceremony.ID {
		t.Fatal("SQL payload round trip changed the ceremony identity or digest")
	}

	decoded.ReasonCode = "tampered_reason"
	tampered, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeHSMCeremony(tampered, decoded.ID, decoded.ParticipantID, string(decoded.State)); err == nil {
		t.Fatal("tampered ceremony payload must fail digest validation")
	}
}
