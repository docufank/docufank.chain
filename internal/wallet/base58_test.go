package wallet

import (
	"bytes"
	"strings"
	"testing"
)

func TestBase58CheckMatchesBitcoinLibVector(t *testing.T) {
	payload := make([]byte, 20)
	encoded, err := EncodeBase58Check(0x00, payload)
	if err != nil {
		t.Fatal(err)
	}
	const want = "1111111111111111111114oLvT2"
	if encoded != want {
		t.Fatalf("encoded = %q, want %q", encoded, want)
	}
	version, decoded, err := DecodeBase58Check(want)
	if err != nil {
		t.Fatal(err)
	}
	if version != 0x00 {
		t.Fatalf("version = %02x, want 00", version)
	}
	if !bytes.Equal(decoded, payload) {
		t.Fatal("decoded payload does not match input")
	}
}

func TestBase58CheckRejectsInvalidInputs(t *testing.T) {
	if _, _, err := DecodeBase58Check(""); err == nil {
		t.Fatal("empty input accepted")
	}
	if _, _, err := DecodeBase58Check("0OIl"); err == nil {
		t.Fatal("invalid alphabet characters accepted")
	}
	encoded, err := EncodeBase58Check(0x44, bytes.Repeat([]byte{0x11}, 20))
	if err != nil {
		t.Fatal(err)
	}
	last := byte(encoded[len(encoded)-1])
	if last == '1' {
		encoded = encoded[:len(encoded)-1] + "2"
	} else {
		encoded = encoded[:len(encoded)-1] + "1"
	}
	if _, _, err := DecodeBase58Check(encoded); err == nil {
		t.Fatal("checksum mutation accepted")
	}
}

func TestLegacyAddressBase58RoundTripDoesNotChangeCanonicalAddress(t *testing.T) {
	const founder = "df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f"
	const version = byte(0x44)
	encoded, err := EncodeAddressBase58(founder, version)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(encoded, AddressPrefix) {
		t.Fatal("Base58 representation unexpectedly uses legacy text prefix")
	}
	decoded, err := DecodeAddressBase58(encoded, version)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != founder {
		t.Fatalf("decoded address = %s, want %s", decoded, founder)
	}
	if !IsValidAddress(founder) {
		t.Fatal("legacy founder address is no longer valid")
	}
	if _, err := DecodeAddressBase58(encoded, version+1); err == nil {
		t.Fatal("address with wrong network version accepted")
	}
}

func TestAddressBase58RejectsMalformedLegacyAddress(t *testing.T) {
	if _, err := EncodeAddressBase58("df1not-an-address", 0x44); err == nil {
		t.Fatal("malformed legacy address accepted")
	}
}
