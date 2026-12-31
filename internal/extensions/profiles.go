// Package extensions registers DOCUFANK service profiles that share the
// native DOCUFANK ledger. Profiles are application-level capabilities only;
// they never create a chain, token, Genesis block, or consensus variant.
package extensions

import (
	"errors"
	"sort"
	"strings"
)

const NativeNetworkID = "docufank-utxo-v2-mainnet"

type ProfileID string

const (
	Jombang    ProfileID = "jombang"
	Bojonegoro ProfileID = "bojonegoro"
)

type Profile struct {
	ID              ProfileID
	DisplayName     string
	NativeNetworkID string
	Enabled         bool
}

// RegisteredProfiles returns a copy of the statically supported extension
// profiles. Both profiles resolve to the same native DOCUFANK network.
func RegisteredProfiles() []Profile {
	return []Profile{
		{ID: Jombang, DisplayName: "DOCUFANK Jombang", NativeNetworkID: NativeNetworkID, Enabled: true},
		{ID: Bojonegoro, DisplayName: "DOCUFANK Bojonegoro", NativeNetworkID: NativeNetworkID, Enabled: true},
	}
}

func Lookup(id ProfileID) (Profile, bool) {
	for _, profile := range RegisteredProfiles() {
		if profile.ID == id {
			return profile, true
		}
	}
	return Profile{}, false
}

// ValidateSelection confirms that a service request selects a registered
// profile and remains pinned to the native ledger identity.
func ValidateSelection(id ProfileID, networkID string) (Profile, error) {
	profile, ok := Lookup(id)
	if !ok {
		return Profile{}, errors.New("unknown DOCUFANK extension profile")
	}
	if !profile.Enabled {
		return Profile{}, errors.New("DOCUFANK extension profile is disabled")
	}
	if strings.TrimSpace(networkID) != profile.NativeNetworkID {
		return Profile{}, errors.New("extension profile must use the native DOCUFANK network")
	}
	return profile, nil
}

// IDs returns stable profile identifiers for CLI/API discovery.
func IDs() []ProfileID {
	profiles := RegisteredProfiles()
	ids := make([]ProfileID, 0, len(profiles))
	for _, profile := range profiles {
		ids = append(ids, profile.ID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
