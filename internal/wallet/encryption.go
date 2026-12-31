package wallet

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	walletcrypto "github.com/docufank/docufank.chain/internal/crypto"
)

const (
	WalletEncryptionVersion = 1
	WalletKDFIterations     = 600000
	WalletSaltSize          = 16
	WalletKeySize           = 32
	WalletCipherName        = "AES-256-GCM"
	WalletKDFName           = "PBKDF2-HMAC-SHA256"
)

var walletAAD = []byte("docufank.wallet.v1")

type encryptedWallet struct {
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Cipher     string `json:"cipher"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// validateWallet memeriksa konsistensi seluruh akun wallet.
func validateWallet(w *Wallet) error {
	if w == nil {
		return errors.New("wallet is nil")
	}

	seen := make(map[string]bool)

	for i, account := range w.Accounts {
		if account.Address == "" || account.Public == "" || account.Private == "" {
			return fmt.Errorf("account %d: address or key is empty", i)
		}

		if !IsValidAddress(account.Address) {
			return fmt.Errorf("account %d: invalid address", i)
		}

		if AddressFromPublic(account.Public) != account.Address {
			return fmt.Errorf("account %d: address does not match public key", i)
		}

		if seen[account.Address] {
			return fmt.Errorf("account %d: duplicate address", i)
		}

		seen[account.Address] = true

		privateBytes := []byte(account.Private)
		kp, err := walletcrypto.KeyPairFromPrivateBytes(privateBytes)
		wipeBytes(privateBytes)
		if err != nil {
			return fmt.Errorf("account %d: invalid private key: %w", i, err)
		}

		if kp.Public != account.Public {
			return fmt.Errorf("account %d: private key does not match public key", i)
		}
	}

	return nil
}

// Encrypt mengenkripsi wallet menggunakan password.
func Encrypt(w *Wallet, password []byte) ([]byte, error) {
	if len(password) < 12 {
		return nil, errors.New("password must contain at least 12 bytes")
	}

	if err := validateWallet(w); err != nil {
		return nil, err
	}

	plaintext, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("marshal wallet: %w", err)
	}
	defer wipeBytes(plaintext)

	salt := make([]byte, WalletSaltSize)

	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	key, err := pbkdf2.Key(
		sha256.New,
		string(password),
		salt,
		WalletKDFIterations,
		WalletKeySize,
	)
	if err != nil {
		return nil, fmt.Errorf("derive encryption key: %w", err)
	}
	defer wipeBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())

	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(
		nil,
		nonce,
		plaintext,
		walletAAD,
	)

	envelope := encryptedWallet{
		Version:    WalletEncryptionVersion,
		KDF:        WalletKDFName,
		Iterations: WalletKDFIterations,
		Cipher:     WalletCipherName,
		Salt:       salt,
		Nonce:      nonce,
		Ciphertext: ciphertext,
	}

	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal encrypted wallet: %w", err)
	}

	return data, nil
}

// Decrypt membuka wallet terenkripsi dan memvalidasi seluruh akun.
func Decrypt(data, password []byte) (*Wallet, error) {
	if len(password) < 12 {
		return nil, errors.New("password must contain at least 12 bytes")
	}

	var envelope encryptedWallet

	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("invalid encrypted wallet format: %w", err)
	}

	if envelope.Version != WalletEncryptionVersion {
		return nil, fmt.Errorf("unsupported wallet version: %d", envelope.Version)
	}

	if envelope.KDF != WalletKDFName || envelope.Cipher != WalletCipherName {
		return nil, errors.New("unsupported wallet encryption algorithm")
	}

	if envelope.Iterations < 100000 || envelope.Iterations > 2000000 {
		return nil, errors.New("invalid PBKDF2 iteration count")
	}

	if len(envelope.Salt) != WalletSaltSize {
		return nil, errors.New("invalid wallet salt")
	}

	if len(envelope.Nonce) != 12 {
		return nil, errors.New("invalid AES-GCM nonce")
	}

	if len(envelope.Ciphertext) == 0 {
		return nil, errors.New("empty wallet ciphertext")
	}

	key, err := pbkdf2.Key(
		sha256.New,
		string(password),
		envelope.Salt,
		envelope.Iterations,
		WalletKeySize,
	)
	if err != nil {
		return nil, fmt.Errorf("derive decryption key: %w", err)
	}
	defer wipeBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	plaintext, err := gcm.Open(
		nil,
		envelope.Nonce,
		envelope.Ciphertext,
		walletAAD,
	)
	if err != nil {
		return nil, errors.New(
			"wallet decryption failed: incorrect password or corrupted data",
		)
	}
	defer wipeBytes(plaintext)

	var w Wallet

	if err := json.Unmarshal(plaintext, &w); err != nil {
		return nil, fmt.Errorf("invalid decrypted wallet: %w", err)
	}

	if err := validateWallet(&w); err != nil {
		return nil, fmt.Errorf("wallet integrity check failed: %w", err)
	}

	return &w, nil
}

// wipeBytes overwrites temporary sensitive byte buffers before they are released.
func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
