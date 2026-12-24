package tx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/docufank/docufank.chain/internal/crypto"
)

const AddressPrefix = "df1"

type Transaction struct {
	From       string `json:"from"`
	FromPublic string `json:"from_public"`
	To         string `json:"to"`
	Amount     int64  `json:"amount"`
	Nonce      int64  `json:"nonce"`
	Signature  string `json:"signature,omitempty"`
}

// Hash mempertahankan format serialisasi transaksi lama.
// Jangan mengubahnya tanpa migrasi protokol.
func (t Transaction) Hash() string {
	record := fmt.Sprintf(
		"%s%s%s%d%d",
		t.From,
		t.FromPublic,
		t.To,
		t.Amount,
		t.Nonce,
	)

	h := sha256.Sum256([]byte(record))
	return hex.EncodeToString(h[:])
}

// AddressFromPublic harus identik dengan algoritma wallet.
func AddressFromPublic(publicHex string) string {
	h := sha256.Sum256([]byte(publicHex))
	return AddressPrefix + hex.EncodeToString(h[:])[:40]
}

func validAddress(addr string) bool {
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

func (t *Transaction) Sign(privateHex string) error {
	if t == nil {
		return fmt.Errorf("transaction is nil")
	}

	if !validAddress(t.From) || !validAddress(t.To) {
		return fmt.Errorf("invalid sender or recipient address")
	}

	if t.Amount <= 0 {
		return fmt.Errorf("amount must be greater than zero")
	}

	if t.Nonce < 0 {
		return fmt.Errorf("nonce cannot be negative")
	}

	kp, err := crypto.KeyPairFromPrivate(privateHex)
	if err != nil {
		return err
	}

	if kp.Public != t.FromPublic {
		return fmt.Errorf("private key does not match sender public key")
	}

	if AddressFromPublic(kp.Public) != t.From {
		return fmt.Errorf("sender address does not match public key")
	}

	sig, err := crypto.Sign(privateHex, t.Hash())
	if err != nil {
		return err
	}

	t.Signature = sig
	return nil
}

func (t Transaction) Verify() bool {
	if !validAddress(t.From) || !validAddress(t.To) {
		return false
	}

	if t.Amount <= 0 || t.Nonce < 0 {
		return false
	}

	if t.FromPublic == "" || t.Signature == "" {
		return false
	}

	// Address pengirim harus benar-benar berasal dari public key.
	if AddressFromPublic(t.FromPublic) != t.From {
		return false
	}

	return crypto.Verify(
		t.FromPublic,
		t.Hash(),
		t.Signature,
	)
}
