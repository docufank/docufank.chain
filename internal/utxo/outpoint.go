package utxo

import (
	"encoding/hex"
	"fmt"
)

// OutPoint menunjuk satu output dari transaksi sebelumnya.
type OutPoint struct {
	TxID  string `json:"txid"`
	Index uint32 `json:"index"`
}

// Validate memeriksa identitas output.
func (o OutPoint) Validate() error {
	if len(o.TxID) != 64 {
		return fmt.Errorf("invalid transaction ID length")
	}

	if _, err := hex.DecodeString(o.TxID); err != nil {
		return fmt.Errorf("invalid transaction ID: %w", err)
	}

	return nil
}
