package wallet

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

var (
	errBase58Empty = errors.New("base58 value is empty")
	errBase58Char  = errors.New("base58 contains an invalid character")
	errBase58Check = errors.New("base58check checksum mismatch")
)

// EncodeBase58Check implements the same version || payload || first-four-bytes
// of double-SHA256 checksum format used by bitcoin/libbase58.
func EncodeBase58Check(version byte, payload []byte) (string, error) {
	if len(payload) == 0 {
		return "", errors.New("base58check payload is empty")
	}
	data := make([]byte, 1+len(payload)+4)
	data[0] = version
	copy(data[1:], payload)
	checksum := doubleSHA256(data[:1+len(payload)])
	copy(data[1+len(payload):], checksum[:4])
	return encodeBase58(data), nil
}

// DecodeBase58Check validates the checksum and returns the version byte and
// payload. It rejects non-canonical encodings and malformed alphabet input.
func DecodeBase58Check(encoded string) (byte, []byte, error) {
	if encoded == "" {
		return 0, nil, errBase58Empty
	}
	decoded, err := decodeBase58(encoded)
	if err != nil {
		return 0, nil, err
	}
	if len(decoded) < 6 {
		return 0, nil, errors.New("base58check value is too short")
	}
	body := decoded[:len(decoded)-4]
	checksum := doubleSHA256(body)
	if subtle.ConstantTimeCompare(decoded[len(decoded)-4:], checksum[:4]) != 1 {
		return 0, nil, errBase58Check
	}
	if encodeBase58(decoded) != encoded {
		return 0, nil, errors.New("non-canonical base58 encoding")
	}
	return body[0], append([]byte(nil), body[1:]...), nil
}

// EncodeAddressBase58 wraps the existing DOCU address hash in Base58Check.
// The caller must supply the network version byte; no default is assigned
// until the DOCU address-version policy is formally selected.
func EncodeAddressBase58(address string, version byte) (string, error) {
	if !IsValidAddress(address) {
		return "", errors.New("invalid legacy DOCU address")
	}
	payload, err := hex.DecodeString(strings.TrimPrefix(address, AddressPrefix))
	if err != nil {
		return "", fmt.Errorf("decode legacy DOCU address: %w", err)
	}
	return EncodeBase58Check(version, payload)
}

// DecodeAddressBase58 converts a Base58Check DOCU address alias back to the
// canonical legacy address representation used by existing V2 transactions.
func DecodeAddressBase58(encoded string, expectedVersion byte) (string, error) {
	version, payload, err := DecodeBase58Check(encoded)
	if err != nil {
		return "", err
	}
	if version != expectedVersion {
		return "", fmt.Errorf("wrong DOCU address version: got %d, want %d", version, expectedVersion)
	}
	if len(payload) != 20 {
		return "", fmt.Errorf("invalid DOCU address payload length: got %d, want 20", len(payload))
	}
	return AddressPrefix + hex.EncodeToString(payload), nil
}

func encodeBase58(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	x := new(big.Int).SetBytes(data)
	base := big.NewInt(58)
	zero := big.NewInt(0)
	mod := new(big.Int)
	var reversed []byte
	for x.Cmp(zero) > 0 {
		x.DivMod(x, base, mod)
		reversed = append(reversed, base58Alphabet[mod.Int64()])
	}
	for _, b := range data {
		if b != 0 {
			break
		}
		reversed = append(reversed, base58Alphabet[0])
	}
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	return string(reversed)
}

func decodeBase58(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, errBase58Empty
	}
	x := new(big.Int)
	base := big.NewInt(58)
	for i := 0; i < len(encoded); i++ {
		index := strings.IndexByte(base58Alphabet, encoded[i])
		if index < 0 {
			return nil, fmt.Errorf("%w: %q", errBase58Char, encoded[i])
		}
		x.Mul(x, base)
		x.Add(x, big.NewInt(int64(index)))
	}
	decoded := x.Bytes()
	leadingZeroes := 0
	for leadingZeroes < len(encoded) && encoded[leadingZeroes] == base58Alphabet[0] {
		leadingZeroes++
	}
	result := make([]byte, leadingZeroes+len(decoded))
	copy(result[leadingZeroes:], decoded)
	return result, nil
}

func doubleSHA256(data []byte) [32]byte {
	first := sha256.Sum256(data)
	return sha256.Sum256(first[:])
}
