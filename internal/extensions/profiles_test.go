package extensions

import "testing"

func TestRegisteredProfilesShareNativeNetwork(t *testing.T) {
	profiles := RegisteredProfiles()
	if len(profiles) != 2 {
		t.Fatalf("expected two extension profiles, got %d", len(profiles))
	}
	for _, id := range []ProfileID{Jombang, Bojonegoro} {
		profile, ok := Lookup(id)
		if !ok || !profile.Enabled {
			t.Fatalf("profile %q should be registered and enabled", id)
		}
		if profile.NativeNetworkID != NativeNetworkID {
			t.Fatalf("profile %q has unexpected network %q", id, profile.NativeNetworkID)
		}
	}
}

func TestValidateSelectionRejectsOtherNetwork(t *testing.T) {
	if _, err := ValidateSelection(Jombang, "attacker-created-network"); err == nil {
		t.Fatal("expected cross-network selection to be rejected")
	}
	if _, err := ValidateSelection("unknown", NativeNetworkID); err == nil {
		t.Fatal("expected unknown profile to be rejected")
	}
}

func TestIDsAreStable(t *testing.T) {
	ids := IDs()
	if len(ids) != 2 || ids[0] != Bojonegoro || ids[1] != Jombang {
		t.Fatalf("unexpected profile IDs: %#v", ids)
	}
}
