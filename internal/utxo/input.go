package utxo

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

// TxInput menunjuk UTXO sebelumnya dan menyimpan bukti kepemilikan.
type TxInput struct {
	PreviousOutPoint OutPoint `json:"previous_outpoint"`
	PublicKey        string   `json:"public_key"`
	Signature        string   `json:"signature"`
}

// SignInput menandatangani satu input transaksi.
func (t *Transaction) SignInput(index int, privateHex string) error {
	if t == nil {
		return fmt.Errorf("transaction is nil")
	}

	if index < 0 || index >= len(t.Inputs) {
		return fmt.Errorf("input index out of range")
	}

	kp, err := crypto.KeyPairFromPrivate(privateHex)
	if err != nil {
		return err
	}

	address := wallet.AddressFromPublic(kp.Public)

	t.Inputs[index].PublicKey = kp.Public
	t.Inputs[index].Signature = ""

	message, err := t.SignatureHash(index)
	if err != nil {
		return err
	}

	signature, err := crypto.Sign(privateHex, message)
	if err != nil {
		return err
	}

	t.Inputs[index].Signature = signature

	// Pastikan public key menghasilkan alamat yang valid.
	if !wallet.IsValidAddress(address) {
		t.Inputs[index].Signature = ""
		return fmt.Errorf("invalid signing address")
	}

	return nil
}
