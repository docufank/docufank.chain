package p2p_utxo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// BuildMiningTemplate returns an unmined V2 block. All fields except Nonce
// and Hash are fixed for the lifetime of the job.
func (n *Node) BuildMiningTemplate(ctx context.Context, minerAddress string) (*utxoblock.BlockV2, error) {
	if ctx == nil {
		return nil, errors.New("mining context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(minerAddress) == "" {
		return nil, errors.New("miner address is empty")
	}
	n.mu.RLock()
	if n.db == nil || len(n.db.Blocks) == 0 {
		n.mu.RUnlock()
		return nil, errors.New("local V2 chain is unavailable")
	}
	blocks := append([]utxoblock.BlockV2(nil), n.db.Blocks...)
	state, err := storage.ReplayV2(n.db, n.rule)
	n.mu.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("verify chain before building template: %w", err)
	}
	if n.rule == nil {
		return nil, errors.New("V2 difficulty rule is required")
	}
	height := uint64(len(blocks))
	previous := blocks[len(blocks)-1]
	difficulty, err := n.rule(height, previous)
	if err != nil {
		return nil, fmt.Errorf("determine V2 difficulty: %w", err)
	}
	working := utxo.NewUTXOSet()
	for outpoint, output := range state.UTXO.Snapshot() {
		if err := working.Add(outpoint, output); err != nil {
			return nil, fmt.Errorf("copy UTXO state: %w", err)
		}
	}
	pending := n.mempool.Snapshot()
	included := make([]utxo.Transaction, 0, len(pending))
	var fees int64
	for _, transaction := range pending {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fee, applyErr := working.ApplyTransaction(transaction)
		if applyErr != nil {
			continue
		}
		if fee < 0 || fee > math.MaxInt64-fees {
			return nil, errors.New("mempool fee total overflow")
		}
		fees += fee
		included = append(included, transaction)
	}
	maxInt := uint64(^uint(0) >> 1)
	if height > maxInt {
		return nil, errors.New("block height exceeds supported monetary height")
	}
	subsidy, err := monetary.Subsidy(int(height))
	if err != nil {
		return nil, fmt.Errorf("calculate V2 subsidy: %w", err)
	}
	remainingMining, err := monetary.RemainingMiningSupply(state.TotalMiningIssued)
	if err != nil {
		return nil, fmt.Errorf("read remaining V2 mining allocation: %w", err)
	}
	if subsidy > remainingMining {
		subsidy = remainingMining
	}
	if fees > math.MaxInt64-subsidy {
		return nil, errors.New("coinbase reward overflow")
	}
	if subsidy+fees <= 0 {
		return nil, errors.New("no mining subsidy or transaction fees remain for a valid coinbase")
	}
	coinbase := utxo.Transaction{
		Version: 1, Coinbase: true, ExtraNonce: height,
		Inputs:  []utxo.TxInput{},
		Outputs: []utxo.TxOutput{{Value: subsidy + fees, Address: minerAddress}},
	}
	if err := coinbase.Outputs[0].Validate(); err != nil {
		return nil, fmt.Errorf("invalid miner payout address: %w", err)
	}
	transactions := make([]utxo.Transaction, 0, len(included)+1)
	transactions = append(transactions, coinbase)
	transactions = append(transactions, included...)
	candidate, err := utxoblock.NewBlockV2(height, previous.Hash, transactions, difficulty)
	if err != nil {
		return nil, fmt.Errorf("construct V2 template: %w", err)
	}
	if candidate.Timestamp <= previous.Timestamp {
		candidate.Timestamp = previous.Timestamp + 1
	}
	candidate.MerkleRoot, err = candidate.CalculateMerkleRoot()
	if err != nil {
		return nil, fmt.Errorf("calculate template Merkle root: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return candidate, nil
}

// SubmitMiningSolution routes a submitted block through the node's ordinary
// full-chain consensus validation, persistence, and peer relay path.
func (n *Node) SubmitMiningSolution(candidate utxoblock.BlockV2) error {
	if err := candidate.ValidateProofOfWork(); err != nil {
		return fmt.Errorf("invalid mining solution: %w", err)
	}
	n.mu.RLock()
	if n.db == nil || len(n.db.Blocks) == 0 {
		n.mu.RUnlock()
		return errors.New("local V2 chain is unavailable")
	}
	tip := n.db.Blocks[len(n.db.Blocks)-1]
	expectedHeight := tip.Height + 1
	expectedPrevious := tip.Hash
	n.mu.RUnlock()
	if candidate.Height != expectedHeight || candidate.PreviousHash != expectedPrevious {
		return errors.New("mining solution is stale: chain tip changed after the template was issued")
	}
	if err := n.acceptBlock(nil, candidate); err != nil {
		return err
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	for _, accepted := range n.db.Blocks {
		if accepted.Hash == candidate.Hash {
			return nil
		}
	}
	return errors.New("mining solution was not activated on the local chain")
}
