package utxoblock

import (
	"fmt"
	"math"
	"strings"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/utxo"
)

// ConsensusState menyimpan state konsensus UTXO dan penerbitan DOCU.
//
// TotalIssued harus mencakup genesis dan seluruh penerbitan mining.
// TotalMiningIssued hanya mencakup koin baru dari mining.
type ConsensusState struct {
	UTXO              *utxo.UTXOSet
	TotalIssued       int64
	TotalMiningIssued int64
}

// NewConsensusState membuat state konsensus dengan alokasi genesis
// 7 juta DOCU sudah diperhitungkan dalam total supply.
//
// Catatan: UTXO genesis harus tetap diinisialisasi secara terpisah.
func NewConsensusState(
	set *utxo.UTXOSet,
	totalMiningIssued int64,
) (*ConsensusState, error) {
	if set == nil {
		return nil, fmt.Errorf("UTXO set is nil")
	}

	if totalMiningIssued < 0 ||
		totalMiningIssued > monetary.MiningAllocation {
		return nil, fmt.Errorf("invalid total mining issuance")
	}

	if totalMiningIssued > monetary.MaximumSupply-monetary.GenesisAllocation {
		return nil, fmt.Errorf("total issuance exceeds maximum supply")
	}

	return &ConsensusState{
		UTXO:              set,
		TotalIssued:       monetary.GenesisAllocation + totalMiningIssued,
		TotalMiningIssued: totalMiningIssued,
	}, nil
}

// ValidateBlockV2 memvalidasi dan menerapkan satu blok V2.
//
// expectedHeight       = tinggi blok yang seharusnya diterima.
// previousHash         = hash blok sebelumnya.
// expectedDifficulty   = difficulty yang diwajibkan aturan konsensus.
//
// State hanya berubah jika seluruh blok berhasil divalidasi.
func ValidateBlockV2(
	b *BlockV2,
	state *ConsensusState,
	expectedHeight uint64,
	previousHash string,
	expectedDifficulty uint8,
) error {
	if b == nil {
		return fmt.Errorf("block v2 is nil")
	}

	if state == nil {
		return fmt.Errorf("consensus state is nil")
	}

	if state.UTXO == nil {
		return fmt.Errorf("consensus UTXO set is nil")
	}

	if b.Version != BlockV2Version {
		return fmt.Errorf("unsupported block version: %d", b.Version)
	}

	if b.Height != expectedHeight {
		return fmt.Errorf(
			"invalid block height: expected %d, got %d",
			expectedHeight,
			b.Height,
		)
	}

	if !isValidHash(previousHash) {
		return fmt.Errorf("invalid expected previous hash")
	}

	if !strings.EqualFold(b.PreviousHash, previousHash) {
		return fmt.Errorf("block previous hash mismatch")
	}

	if expectedDifficulty > MaxBlockV2Difficulty {
		return ErrInvalidDifficulty
	}

	if b.Difficulty != expectedDifficulty {
		return fmt.Errorf(
			"unexpected difficulty: expected %d, got %d",
			expectedDifficulty,
			b.Difficulty,
		)
	}

	if b.Timestamp <= 0 {
		return fmt.Errorf("invalid block timestamp")
	}

	if err := b.ValidateProofOfWork(); err != nil {
		return fmt.Errorf("block proof of work failed: %w", err)
	}

	if len(b.Transactions) == 0 {
		return fmt.Errorf("block has no coinbase transaction")
	}

	// Hanya transaksi pertama yang boleh menjadi coinbase.
	coinbase := b.Transactions[0]

	if !coinbase.Coinbase {
		return fmt.Errorf("first transaction must be coinbase")
	}

	for index := 1; index < len(b.Transactions); index++ {
		if b.Transactions[index].Coinbase {
			return fmt.Errorf(
				"multiple coinbase transactions: index %d",
				index,
			)
		}
	}

	// Pastikan catatan supply konsisten dengan alokasi genesis.
	if state.TotalMiningIssued < 0 ||
		state.TotalMiningIssued > monetary.MiningAllocation {
		return fmt.Errorf("invalid total mining issuance")
	}

	if state.TotalIssued != monetary.GenesisAllocation+state.TotalMiningIssued {
		return fmt.Errorf("inconsistent total issuance accounting")
	}

	if state.TotalIssued < 0 ||
		state.TotalIssued > monetary.MaximumSupply {
		return fmt.Errorf("invalid total issued supply")
	}

	maxInt := uint64(^uint(0) >> 1)

	if expectedHeight > maxInt {
		return fmt.Errorf("block height exceeds supported monetary height")
	}

	subsidy, err := monetary.Subsidy(int(expectedHeight))
	if err != nil {
		return fmt.Errorf("calculate block subsidy: %w", err)
	}

	// Hitung fee transaksi reguler pada ApplyBlock.
	// Batas awal reward adalah subsidy; fee akan ditambahkan
	// setelah seluruh transaksi reguler berhasil divalidasi.
	regular := b.Transactions[1:]

	// Terapkan transaksi ke salinan sementara terlebih dahulu.
	// Untuk menghitung fee tanpa mengubah state asli, gunakan
	// salinan UTXO melalui snapshot.
	temporary := utxo.NewUTXOSet()

	for outpoint, output := range state.UTXO.Snapshot() {
		if err := temporary.Add(outpoint, output); err != nil {
			return fmt.Errorf("copy UTXO state: %w", err)
		}
	}

	// Terapkan transaksi reguler pada salinan sementara.
	var totalFees int64

	for index, transaction := range regular {
		if transaction.Coinbase {
			return fmt.Errorf("unexpected coinbase at transaction %d", index+1)
		}

		fee, err := temporary.ApplyTransaction(transaction)
		if err != nil {
			return fmt.Errorf(
				"transaction %d validation failed: %w",
				index+1,
				err,
			)
		}

		if fee > math.MaxInt64-totalFees {
			return fmt.Errorf("transaction fee overflow")
		}

		totalFees += fee
	}

	if totalFees > math.MaxInt64-subsidy {
		return fmt.Errorf("block reward overflow")
	}

	maxReward := subsidy + totalFees

	// Hitung total output coinbase.
	var coinbaseTotal int64

	for index, output := range coinbase.Outputs {
		if err := output.Validate(); err != nil {
			return fmt.Errorf("coinbase output %d: %w", index, err)
		}

		if output.Value > math.MaxInt64-coinbaseTotal {
			return fmt.Errorf("coinbase output amount overflow")
		}

		coinbaseTotal += output.Value
	}

	if coinbaseTotal > maxReward {
		return fmt.Errorf(
			"coinbase reward exceeds subsidy plus fees: maximum %d, got %d",
			maxReward,
			coinbaseTotal,
		)
	}

	// Fee adalah DOCU yang sudah diterbitkan.
	// Penerbitan baru = coinbase - fee, minimum nol.
	newMiningIssued := int64(0)

	if coinbaseTotal > totalFees {
		newMiningIssued = coinbaseTotal - totalFees
	}

	if err := monetary.ValidateMiningIssuance(
		state.TotalMiningIssued,
		newMiningIssued,
	); err != nil {
		return fmt.Errorf("mining issuance rejected: %w", err)
	}

	if err := monetary.ValidateIssuance(
		state.TotalIssued,
		newMiningIssued,
	); err != nil {
		return fmt.Errorf("total supply rejected: %w", err)
	}

	// Semua validasi sudah lolos. Terapkan blok ke UTXO asli
	// secara atomik.
	if _, err := state.UTXO.ApplyBlock(
		regular,
		coinbase,
		maxReward,
	); err != nil {
		return fmt.Errorf("apply block UTXO changes: %w", err)
	}

	// Update catatan supply setelah UTXO berhasil di-commit.
	state.TotalMiningIssued += newMiningIssued
	state.TotalIssued += newMiningIssued

	return nil
}
