package p2p_utxo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// MineBlock constructs and mines one consensus-valid V2 block for minerAddress.
// The reward follows V2 monetary.Subsidy; V3's separate 50 DOCU schedule is
// intentionally not used here. Included mempool fees are paid to this miner.
func (n *Node) MineBlock(ctx context.Context, minerAddress string) (*utxoblock.BlockV2, error) {
	if ctx == nil {
		return nil, errors.New("mining context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if minerAddress == "" {
		return nil, errors.New("miner address is empty")
	}

	n.mu.RLock()
	if n.db == nil || len(n.db.Blocks) == 0 {
		n.mu.RUnlock()
		return nil, errors.New("local V2 chain is unavailable")
	}
	baseBlocks := append([]utxoblock.BlockV2(nil), n.db.Blocks...)
	state, err := storage.ReplayV2(n.db, n.rule)
	n.mu.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("verify chain before mining: %w", err)
	}

	height := uint64(len(baseBlocks))
	previous := baseBlocks[len(baseBlocks)-1]
	if n.rule == nil {
		return nil, errors.New("V2 difficulty rule is required for mining")
	}
	difficulty, err := n.rule(height, previous)
	if err != nil {
		return nil, fmt.Errorf("determine V2 mining difficulty: %w", err)
	}

	working := utxo.NewUTXOSet()
	for outpoint, output := range state.UTXO.Snapshot() {
		if err := working.Add(outpoint, output); err != nil {
			return nil, fmt.Errorf("copy mining UTXO state: %w", err)
		}
	}

	pending := n.mempool.Snapshot()
	included := make([]utxo.Transaction, 0, len(pending))
	var totalFees int64
	for _, transaction := range pending {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fee, applyErr := working.ApplyTransaction(transaction)
		if applyErr != nil {
			continue
		}
		if fee < 0 || fee > math.MaxInt64-totalFees {
			return nil, errors.New("mempool fee total overflow")
		}
		totalFees += fee
		included = append(included, transaction)
	}

	subsidy, err := monetary.Subsidy(int(height))
	if err != nil {
		return nil, fmt.Errorf("calculate V2 subsidy: %w", err)
	}
	if totalFees > math.MaxInt64-subsidy {
		return nil, errors.New("V2 coinbase reward overflow")
	}
	reward := subsidy + totalFees
	coinbase := utxo.Transaction{
		Version:    1,
		Coinbase:   true,
		ExtraNonce: height,
		Inputs:     []utxo.TxInput{},
		Outputs:    []utxo.TxOutput{{Value: reward, Address: minerAddress}},
	}
	if err := coinbase.Outputs[0].Validate(); err != nil {
		return nil, fmt.Errorf("invalid miner payout address: %w", err)
	}

	transactions := make([]utxo.Transaction, 0, len(included)+1)
	transactions = append(transactions, coinbase)
	transactions = append(transactions, included...)
	block, err := utxoblock.NewBlockV2(height, previous.Hash, transactions, difficulty)
	if err != nil {
		return nil, fmt.Errorf("construct V2 block: %w", err)
	}
	if block.Timestamp <= previous.Timestamp {
		block.Timestamp = previous.Timestamp + 1
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := block.Mine(); err != nil {
		return nil, fmt.Errorf("mine V2 proof of work: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := n.acceptBlock(nil, *block); err != nil {
		return nil, fmt.Errorf("mined block failed local consensus acceptance or persistence: %w", err)
	}
	return block, nil
}

// MineOnce mines a single block without requiring a long-running mining loop.
func (n *Node) MineOnce(minerAddress string) (*utxoblock.BlockV2, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return n.MineBlock(ctx, minerAddress)
}
