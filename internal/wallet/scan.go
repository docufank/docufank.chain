package wallet

import (
	"fmt"
	"math"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/tx"
)

type TransactionRecord struct {
	BlockHeight int            `json:"block_height"`
	Timestamp   int64          `json:"timestamp"`
	Direction   string         `json:"direction"`
	Transaction tx.Transaction `json:"transaction"`
}

type AccountSummary struct {
	Label        string              `json:"label"`
	Address      string              `json:"address"`
	Balance      int64               `json:"balance"`
	Nonce        int64               `json:"nonce"`
	Transactions []TransactionRecord `json:"transactions"`
}

type ScanResult struct {
	Accounts     []AccountSummary `json:"accounts"`
	TotalBalance int64            `json:"total_balance"`
	BlockHeight  int              `json:"block_height"`
}

func (w *Wallet) Scan(c *chain.Chain) (ScanResult, error) {
	if w == nil {
		return ScanResult{}, fmt.Errorf("wallet is nil")
	}

	if c == nil {
		return ScanResult{}, fmt.Errorf("chain is nil")
	}

	if len(w.Accounts) == 0 {
		return ScanResult{}, fmt.Errorf("wallet has no accounts")
	}

	// Validasi seluruh akun wallet.
	accountIndexes := make(map[string]int, len(w.Accounts))
	result := ScanResult{
		Accounts: make([]AccountSummary, 0, len(w.Accounts)),
	}

	for _, account := range w.Accounts {
		if account.Address == "" || account.Public == "" || account.Private == "" {
			return ScanResult{}, fmt.Errorf(
				"incomplete wallet account: %s",
				account.Label,
			)
		}

		if !IsValidAddress(account.Address) {
			return ScanResult{}, fmt.Errorf(
				"invalid wallet address: %s",
				account.Address,
			)
		}

		if AddressFromPublic(account.Public) != account.Address {
			return ScanResult{}, fmt.Errorf(
				"wallet address does not match public key: %s",
				account.Address,
			)
		}

		kp, err := crypto.KeyPairFromPrivate(account.Private)
		if err != nil {
			return ScanResult{}, fmt.Errorf(
				"invalid private key for %s: %w",
				account.Address,
				err,
			)
		}

		if kp.Public != account.Public {
			return ScanResult{}, fmt.Errorf(
				"private key does not match public key: %s",
				account.Address,
			)
		}

		if _, exists := accountIndexes[account.Address]; exists {
			return ScanResult{}, fmt.Errorf(
				"duplicate wallet address: %s",
				account.Address,
			)
		}

		accountIndexes[account.Address] = len(result.Accounts)

		result.Accounts = append(result.Accounts, AccountSummary{
			Label:        account.Label,
			Address:      account.Address,
			Transactions: []TransactionRecord{},
		})
	}

	// Jangan menghitung saldo dari blockchain yang tidak valid.
	if err := c.Validate(); err != nil {
		return ScanResult{}, fmt.Errorf("blockchain validation failed: %w", err)
	}

	// Mulai dari alokasi genesis.
	st := state.New()

	if err := st.ApplyGenesisChecked(c.Alloc); err != nil {
		return ScanResult{}, fmt.Errorf("genesis state error: %w", err)
	}

	// Pindai transaksi setiap block.
	for blockIndex := 1; blockIndex < len(c.Blocks); blockIndex++ {
		b := c.Blocks[blockIndex]

		for _, transaction := range b.Transactions {
			fromIndex, senderOwned := accountIndexes[transaction.From]
			toIndex, receiverOwned := accountIndexes[transaction.To]

			if senderOwned && receiverOwned &&
				transaction.From == transaction.To {
				result.Accounts[fromIndex].Transactions = append(
					result.Accounts[fromIndex].Transactions,
					TransactionRecord{
						BlockHeight: b.Index,
						Timestamp:   b.Timestamp,
						Direction:   "self",
						Transaction: transaction,
					},
				)
				continue
			}

			if senderOwned {
				result.Accounts[fromIndex].Transactions = append(
					result.Accounts[fromIndex].Transactions,
					TransactionRecord{
						BlockHeight: b.Index,
						Timestamp:   b.Timestamp,
						Direction:   "sent",
						Transaction: transaction,
					},
				)
			}

			if receiverOwned {
				result.Accounts[toIndex].Transactions = append(
					result.Accounts[toIndex].Transactions,
					TransactionRecord{
						BlockHeight: b.Index,
						Timestamp:   b.Timestamp,
						Direction:   "received",
						Transaction: transaction,
					},
				)
			}
		}

		if err := st.ApplyBlock(b); err != nil {
			return ScanResult{}, fmt.Errorf(
				"failed to apply block %d: %w",
				b.Index,
				err,
			)
		}
	}

	// Ambil saldo dan nonce akhir setiap akun.
	for i := range result.Accounts {
		account := &result.Accounts[i]
		account.Balance = st.Balance(account.Address)
		account.Nonce = st.Nonce(account.Address)

		if account.Balance < 0 ||
			result.TotalBalance > math.MaxInt64-account.Balance {
			return ScanResult{}, fmt.Errorf("wallet total balance overflow")
		}

		result.TotalBalance += account.Balance
	}

	result.BlockHeight = len(c.Blocks) - 1

	return result, nil
}
