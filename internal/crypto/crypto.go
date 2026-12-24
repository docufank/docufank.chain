package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

type KeyPair struct {
	Public  string `json:"public"`
	Private string `json:"private"`
}

func GenerateKeyPair() (KeyPair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	return KeyPair{
		Public:  hex.EncodeToString(pub),
		Private: hex.EncodeToString(priv),
	}, nil
}

func KeyPairFromPrivate(privateHex string) (KeyPair, error) {
	priv, err := hex.DecodeString(privateHex)
	if err != nil {
		return KeyPair{}, err
	}
	if len(priv) != ed25519.PrivateKeySize {
		return KeyPair{}, fmt.Errorf("invalid private key length")
	}
	pub := ed25519.PrivateKey(priv).Public().(ed25519.PublicKey)
	return KeyPair{
		Public:  hex.EncodeToString(pub),
		Private: privateHex,
	}, nil
}

func Sign(privateHex, message string) (string, error) {
	priv, err := hex.DecodeString(privateHex)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(ed25519.PrivateKey(priv), []byte(message))
	return hex.EncodeToString(sig), nil
}

func Verify(publicHex, message, signatureHex string) bool {
	pub, err := hex.DecodeString(publicHex)
	if err != nil {
		return false
	}
	sig, err := hex.DecodeString(signatureHex)
	if err != nil {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), []byte(message), sig)
}
