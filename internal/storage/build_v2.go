package storage

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// BuildDatabaseV2FromBlocks reconstructs a candidate UTXO database from a
// complete Genesis-first block sequence. It validates every block against
// the supplied network difficulty rule and derives all cached state by replay.
func BuildDatabaseV2FromBlocks(
	blocks []utxoblock.BlockV2,
	difficultyRule DifficultyRuleV2,
) (*DatabaseV2, error) {
	if len(blocks) == 0 {
		return nil, fmt.Errorf("candidate block sequence is empty")
	}
	genesis, state, err := utxoblock.NewGenesisStateV2()
	if err != nil {
		return nil, fmt.Errorf("initialize candidate Genesis: %w", err)
	}
	if blocks[0].Hash != genesis.Hash {
		return nil, fmt.Errorf("candidate chain does not start with configured Genesis")
	}
	if err := utxoblock.ValidateGenesisBlockV2(&blocks[0]); err != nil {
		return nil, fmt.Errorf("candidate Genesis is invalid: %w", err)
	}

	candidateBlocks := append([]utxoblock.BlockV2(nil), blocks...)
	for index := 1; index < len(candidateBlocks); index++ {
		if difficultyRule == nil {
			return nil, fmt.Errorf("difficulty rule is required at block height %d", index)
		}
		previous := candidateBlocks[index-1]
		current := &candidateBlocks[index]
		expectedDifficulty, err := difficultyRule(uint64(index), previous)
		if err != nil {
			return nil, fmt.Errorf("difficulty at height %d: %w", index, err)
		}
		if err := utxoblock.ValidateBlockV2(
			current, state, uint64(index), previous.Hash, expectedDifficulty,
		); err != nil {
			return nil, fmt.Errorf("candidate block %d rejected: %w", index, err)
		}
	}

	candidate := &DatabaseV2{
		Version:           StorageV2Version,
		GenesisHash:       genesis.Hash,
		Blocks:            candidateBlocks,
		TotalIssued:       state.TotalIssued,
		TotalMiningIssued: state.TotalMiningIssued,
	}
	if err := candidate.captureUTXOs(state.UTXO); err != nil {
		return nil, fmt.Errorf("capture candidate UTXO state: %w", err)
	}
	if _, err := ReplayV2(candidate, difficultyRule); err != nil {
		return nil, fmt.Errorf("candidate full replay failed: %w", err)
	}
	return candidate, nil
}
