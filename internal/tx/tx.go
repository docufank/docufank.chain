package tx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/docufank/docufank.chain/internal/crypto"
)

type Transaction struct {
	From       string `json:"from"`
	FromPublic string `json:"from_public"`
	To         string `json:"to"`
	Amount     int64  `json:"amount"`
	Nonce      int64  `json:"nonce"`
	Signature  string `json:"signature,omitempty"`
}

func (t Transaction) Hash() string {
	record := fmt.Sprintf("%s%s%s%d%d", t.From, t.FromPublic, t.To, t.Amount, t.Nonce)
	h := sha256.Sum256([]byte(record))
	return hex.EncodeToString(h[:])
}

func (t *Transaction) Sign(privateHex string) error {
	sig, err := crypto.Sign(privateHex, t.Hash())
	if err != nil {
		return err
	}
	t.Signature = sig
	return nil
}

func (t Transaction) Verify() bool {
	if t.From == "" || t.To == "" || t.Amount <= 0 || t.FromPublic == "" {
		return false
	}
	return crypto.Verify(t.FromPublic, t.Hash(), t.Signature)
}
