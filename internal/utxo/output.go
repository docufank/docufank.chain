package utxo

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/wallet"
)

// TxOutput adalah output transaksi yang dapat dibelanjakan.
type TxOutput struct {
	Value   int64  `json:"value"`
	Address string `json:"address"`
}

// Validate memeriksa nilai dan alamat output.
func (o TxOutput) Validate() error {
	if o.Value <= 0 {
		return fmt.Errorf("output value must be greater than zero")
	}

	if !wallet.IsValidAddress(o.Address) {
		return fmt.Errorf("invalid output address")
	}

	return nil
}
