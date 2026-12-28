package p2p_utxo

import "testing"

func TestStrictJSONRejectsUnknownFields(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true,"unexpected":1}`), &payload); err == nil {
		t.Fatal("expected unknown field to be rejected")
	}
}

func TestStrictJSONRejectsTrailingValues(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true} {}`), &payload); err == nil {
		t.Fatal("expected trailing JSON value to be rejected")
	}
}

func TestStrictJSONAcceptsValidPayload(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true}`), &payload); err != nil {
		t.Fatalf("valid payload rejected: %v", err)
	}
	if !payload.Accepted {
		t.Fatal("accepted flag was not decoded")
	}
}
