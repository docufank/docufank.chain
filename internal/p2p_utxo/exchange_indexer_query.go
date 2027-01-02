package p2p_utxo

import (
	"sort"
	"strings"
)

// AddressTransactions returns active-chain transactions touching an address.
// The current sidecar format does not yet persist a dedicated address-history
// index, so this correctness-first implementation scans the indexed tx set.
func (i *ExchangeIndexer) AddressTransactions(address string) []indexedTransaction {
	if i == nil || strings.TrimSpace(address) == "" {
		return nil
	}
	i.mu.RLock()
	defer i.mu.RUnlock()

	records := make([]indexedTransaction, 0)
	for _, record := range i.snapshot.Transactions {
		touches := false
		for _, output := range record.Transaction.Outputs {
			if output.Address == address {
				touches = true
				break
			}
		}
		if !touches && !record.Transaction.Coinbase {
			for _, input := range record.Transaction.Inputs {
				previous, ok := i.snapshot.Transactions[strings.ToLower(input.PreviousOutPoint.TxID)]
				if !ok || uint64(input.PreviousOutPoint.Index) >= uint64(len(previous.Transaction.Outputs)) {
					continue
				}
				if previous.Transaction.Outputs[input.PreviousOutPoint.Index].Address == address {
					touches = true
					break
				}
			}
		}
		if touches {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(a, b int) bool {
		if records[a].BlockHeight != records[b].BlockHeight {
			return records[a].BlockHeight > records[b].BlockHeight
		}
		left, _ := records[a].Transaction.ID()
		right, _ := records[b].Transaction.ID()
		return left > right
	})
	return records
}
