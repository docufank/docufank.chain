package p2p_utxo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const exchangeIndexVersion uint32 = 1

type indexedTransaction struct {
	Transaction utxo.Transaction `json:"transaction"`
	BlockHash   string           `json:"block_hash"`
	BlockHeight uint64           `json:"block_height"`
}

type indexedAddressUTXO struct {
	OutPoint utxo.OutPoint `json:"outpoint"`
	Output   utxo.TxOutput `json:"output"`
}

type exchangeIndexSnapshot struct {
	Version      uint32                          `json:"version"`
	Checksum     string                          `json:"checksum"`
	GenesisHash  string                          `json:"genesis_hash"`
	BlockHashes  []string                        `json:"block_hashes"`
	Transactions map[string]indexedTransaction   `json:"transactions"`
	AddressUTXOs map[string][]indexedAddressUTXO `json:"address_utxos"`
}

// ExchangeIndexer maintains transaction and address indexes for the active
// chain. If any indexed block hash changes, it rebuilds from genesis. This
// deliberately favors correctness over incremental reorg performance.
type ExchangeIndexer struct {
	mu       sync.RWMutex
	path     string
	snapshot exchangeIndexSnapshot
	verified bool
}

func NewExchangeIndexer(path string) (*ExchangeIndexer, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("exchange index path is empty")
	}
	indexer := &ExchangeIndexer{path: path}
	data, err := os.ReadFile(path)
	if err == nil {
		var snapshot exchangeIndexSnapshot
		if decodeErr := json.Unmarshal(data, &snapshot); decodeErr == nil && snapshot.Version == exchangeIndexVersion && snapshot.Checksum != "" && snapshot.Checksum == exchangeSnapshotChecksum(snapshot) {
			indexer.snapshot = snapshot
			indexer.verified = true
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read exchange index: %w", err)
	}
	return indexer, nil
}

// Sync atomically rebuilds stale or reorged indexes against the supplied
// already-validated active chain. A persisted index is never trusted unless
// every indexed block hash matches the current active chain prefix.
func (i *ExchangeIndexer) Sync(genesisHash string, blocks []utxoblock.BlockV2) error {
	if i == nil {
		return errors.New("exchange indexer is nil")
	}
	if len(blocks) == 0 {
		return errors.New("cannot index an empty chain")
	}
	if blocks[0].Hash != genesisHash {
		return errors.New("exchange index genesis mismatch")
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	if i.matchesActiveChain(genesisHash, blocks) {
		return nil
	}

	next := exchangeIndexSnapshot{
		Version:      exchangeIndexVersion,
		GenesisHash:  genesisHash,
		BlockHashes:  make([]string, 0, len(blocks)),
		Transactions: make(map[string]indexedTransaction),
		AddressUTXOs: make(map[string][]indexedAddressUTXO),
	}
	for height, block := range blocks {
		if uint64(height) != block.Height {
			return fmt.Errorf("non-contiguous block height at %d", height)
		}
		if height > 0 && block.PreviousHash != blocks[height-1].Hash {
			return fmt.Errorf("broken active-chain link at height %d", height)
		}
		next.BlockHashes = append(next.BlockHashes, block.Hash)
		for _, tx := range block.Transactions {
			txid, err := tx.ID()
			if err != nil {
				return fmt.Errorf("calculate transaction ID at height %d: %w", height, err)
			}
			txid = strings.ToLower(txid)
			if _, exists := next.Transactions[txid]; exists {
				return fmt.Errorf("duplicate transaction ID %s", txid)
			}

			if !tx.Coinbase {
				for _, input := range tx.Inputs {
					previous := strings.ToLower(input.PreviousOutPoint.TxID)
					previousTx, ok := next.Transactions[previous]
					if !ok || uint64(input.PreviousOutPoint.Index) >= uint64(len(previousTx.Transaction.Outputs)) {
						return fmt.Errorf("transaction %s spends unknown output %s:%d", txid, previous, input.PreviousOutPoint.Index)
					}
					output := previousTx.Transaction.Outputs[input.PreviousOutPoint.Index]
					addressEntries := next.AddressUTXOs[output.Address]
					found := false
					for entryIndex, entry := range addressEntries {
						if entry.OutPoint == input.PreviousOutPoint {
							next.AddressUTXOs[output.Address] = append(addressEntries[:entryIndex], addressEntries[entryIndex+1:]...)
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("transaction %s double-spends or references missing output %s:%d", txid, previous, input.PreviousOutPoint.Index)
					}
				}
			}

			next.Transactions[txid] = indexedTransaction{Transaction: tx, BlockHash: block.Hash, BlockHeight: block.Height}
			for outputIndex, output := range tx.Outputs {
				outpoint := utxo.OutPoint{TxID: txid, Index: uint32(outputIndex)}
				for _, entry := range next.AddressUTXOs[output.Address] {
					if entry.OutPoint == outpoint {
						return fmt.Errorf("duplicate output %s:%d", txid, outputIndex)
					}
				}
				next.AddressUTXOs[output.Address] = append(next.AddressUTXOs[output.Address], indexedAddressUTXO{
					OutPoint: outpoint,
					Output:   output,
				})
			}
		}
	}
	next.Checksum = exchangeSnapshotChecksum(next)
	if err := i.persist(next); err != nil {
		return err
	}
	i.snapshot = next
	i.verified = true
	return nil
}

func (i *ExchangeIndexer) matchesActiveChain(genesisHash string, blocks []utxoblock.BlockV2) bool {
	return i.verified && i.snapshot.Version == exchangeIndexVersion &&
		i.snapshot.GenesisHash == genesisHash &&
		uint64(len(i.snapshot.BlockHashes)) == uint64(len(blocks)) &&
		len(i.snapshot.BlockHashes) > 0 &&
		i.snapshot.BlockHashes[len(i.snapshot.BlockHashes)-1] == blocks[len(blocks)-1].Hash
}

// MatchesTip uses the cryptographic block-header chain commitment: an
// identical active tip hash at an identical height and genesis identifies
// the same ancestry, barring a hash collision.
func (i *ExchangeIndexer) MatchesTip(genesisHash string, height uint64, tipHash string) bool {
	if i == nil {
		return false
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.verified && i.snapshot.Version == exchangeIndexVersion &&
		i.snapshot.GenesisHash == genesisHash &&
		uint64(len(i.snapshot.BlockHashes)) == height+1 &&
		len(i.snapshot.BlockHashes) > 0 &&
		i.snapshot.BlockHashes[len(i.snapshot.BlockHashes)-1] == tipHash
}

// exchangeSnapshotChecksum detects accidental corruption and incomplete writes.
// It is not authentication against a local attacker who can rewrite both data and checksum.
func exchangeSnapshotChecksum(snapshot exchangeIndexSnapshot) string {
	snapshot.Checksum = ""
	data, err := json.Marshal(snapshot)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (i *ExchangeIndexer) persist(snapshot exchangeIndexSnapshot) error {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode exchange index: %w", err)
	}
	dir := filepath.Dir(i.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create exchange index directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, filepath.Base(i.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create exchange index temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, i.path); err != nil {
		return fmt.Errorf("replace exchange index: %w", err)
	}
	return nil
}

func (i *ExchangeIndexer) Transaction(txid string) (indexedTransaction, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	record, ok := i.snapshot.Transactions[strings.ToLower(txid)]
	return record, ok
}

func (i *ExchangeIndexer) AddressUTXOs(address string) map[utxo.OutPoint]utxo.TxOutput {
	i.mu.RLock()
	defer i.mu.RUnlock()
	result := make(map[utxo.OutPoint]utxo.TxOutput)
	for _, entry := range i.snapshot.AddressUTXOs[address] {
		result[entry.OutPoint] = entry.Output
	}
	return result
}
