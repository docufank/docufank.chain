package wallet

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const AddressPrefix = "df1"

// AddressFromPublic menghasilkan alamat pendek dari public key hex.
func AddressFromPublic(publicHex string) string {
	h := sha256.Sum256([]byte(publicHex))
	return AddressPrefix + hex.EncodeToString(h[:])[:40]
}

func IsValidAddress(addr string) bool {
	if !strings.HasPrefix(addr, AddressPrefix) {
		return false
	}
	body := strings.TrimPrefix(addr, AddressPrefix)
	if len(body) != 40 {
		return false
	}
	_, err := hex.DecodeString(body)
	return err == nil
}
