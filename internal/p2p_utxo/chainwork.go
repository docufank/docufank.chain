package p2p_utxo

import (
	"fmt"
	"math/big"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// BlockWork returns the expected work represented by one non-genesis block.
// This chain uses hexadecimal leading-zero difficulty, so each difficulty
// unit multiplies expected work by 16. The Genesis block contributes zero.
func BlockWork(block utxoblock.BlockV2) (*big.Int, error) {
	if block.Height == 0 {
		if err := utxoblock.ValidateGenesisBlockV2(&block); err != nil {
			return nil, fmt.Errorf("invalid genesis block: %w", err)
		}
		return new(big.Int), nil
	}
	if block.Difficulty > utxoblock.MaxBlockV2Difficulty {
		return nil, fmt.Errorf("difficulty %d exceeds maximum", block.Difficulty)
	}
	if err := block.ValidateProofOfWork(); err != nil {
		return nil, fmt.Errorf("invalid proof of work at height %d: %w", block.Height, err)
	}
	work := big.NewInt(1)
	work.Lsh(work, uint(block.Difficulty)*4)
	return work, nil
}

// CumulativeWork validates the block linkage and proof-of-work headers, then
// sums expected work. Full transaction/UTXO consensus validation must also
// succeed before a candidate chain is eligible for activation.
func CumulativeWork(blocks []utxoblock.BlockV2) (*big.Int, error) {
	if len(blocks) == 0 {
		return nil, fmt.Errorf("candidate chain is empty")
	}
	if blocks[0].Hash != utxoblock.GenesisHashV2 {
		return nil, fmt.Errorf("candidate chain has a different genesis")
	}
	if err := utxoblock.ValidateGenesisBlockV2(&blocks[0]); err != nil {
		return nil, fmt.Errorf("invalid candidate genesis: %w", err)
	}

	total := new(big.Int)
	for index := 1; index < len(blocks); index++ {
		block := blocks[index]
		previous := blocks[index-1]
		if block.Height != uint64(index) {
			return nil, fmt.Errorf("invalid candidate height at index %d", index)
		}
		if block.PreviousHash != previous.Hash {
			return nil, fmt.Errorf("candidate chain linkage mismatch at height %d", block.Height)
		}
		work, err := BlockWork(block)
		if err != nil {
			return nil, err
		}
		total.Add(total, work)
	}
	return total, nil
}

// CompareCumulativeWork compares two Genesis-bound candidate chains.
// Returns 1 when candidate has more work, -1 when local has more work,
// and 0 when their cumulative work is equal. This does not by itself
// authorize a reorganization; callers must validate full UTXO consensus.
func CompareCumulativeWork(local, candidate []utxoblock.BlockV2) (int, error) {
	localWork, err := CumulativeWork(local)
	if err != nil {
		return 0, fmt.Errorf("calculate local chain work: %w", err)
	}
	candidateWork, err := CumulativeWork(candidate)
	if err != nil {
		return 0, fmt.Errorf("calculate candidate chain work: %w", err)
	}
	return candidateWork.Cmp(localWork), nil
}
