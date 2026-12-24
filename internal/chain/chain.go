package chain

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/state"
)

const DefaultDifficulty = 2

type Chain struct {
	Blocks []block.Block    `json:"blocks"`
	Alloc  map[string]int64 `json:"alloc,omitempty"`
}

func New() *Chain {
	return NewWithAlloc(nil)
}

func NewWithAlloc(alloc map[string]int64) *Chain {
	genesis := block.New(0, "0", "genesis", DefaultDifficulty)
	if alloc == nil {
		alloc = map[string]int64{}
	}
	return &Chain{Blocks: []block.Block{genesis}, Alloc: alloc}
}

func (c *Chain) Add(docHash string) block.Block {
	return c.AddDifficulty(docHash, DefaultDifficulty)
}

func (c *Chain) AddDifficulty(docHash string, difficulty int) block.Block {
	prev := c.Blocks[len(c.Blocks)-1]
	b := block.New(len(c.Blocks), prev.Hash, docHash, difficulty)
	c.Blocks = append(c.Blocks, b)
	return b
}

func (c *Chain) AddSigned(docHash, privateKeyHex string, difficulty int) (block.Block, error) {
	kp, err := crypto.KeyPairFromPrivate(privateKeyHex)
	if err != nil {
		return block.Block{}, err
	}
	prev := c.Blocks[len(c.Blocks)-1]
	b := block.New(len(c.Blocks), prev.Hash, docHash, difficulty)
	b.Signer = kp.Public
	b.Mine()
	sig, err := crypto.Sign(privateKeyHex, b.Hash)
	if err != nil {
		return block.Block{}, err
	}
	b.Signature = sig
	c.Blocks = append(c.Blocks, b)
	return b, nil
}

func (c *Chain) MineFromMempool(m *mempool.Mempool, st *state.State, difficulty int) (block.Block, error) {
	txs := m.Sorted()
	if len(txs) == 0 {
		return block.Block{}, fmt.Errorf("mempool empty")
	}
	prev := c.Blocks[len(c.Blocks)-1]
	b := block.New(len(c.Blocks), prev.Hash, "", difficulty)
	b.Transactions = txs
	b.Mine()
	stCopy := state.New()
	stCopy.ApplyGenesis(c.Alloc)
	stCopy.Accounts = copyAccounts(st.Accounts)
	for _, t := range txs {
		if err := stCopy.ApplyTx(t.From, t.To, t.Amount, t.Nonce); err != nil {
			return block.Block{}, err
		}
	}
	c.Blocks = append(c.Blocks, b)
	m.Drain()
	return b, nil
}

func copyAccounts(src map[string]state.Account) map[string]state.Account {
	dst := make(map[string]state.Account, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (c *Chain) Validate() error {
	st := state.New()
	st.ApplyGenesis(c.Alloc)
	for i := 1; i < len(c.Blocks); i++ {
		cur := c.Blocks[i]
		prev := c.Blocks[i-1]
		if cur.PrevHash != prev.Hash {
			return fmt.Errorf("prev hash mismatch at index %d", cur.Index)
		}
		if cur.Hash != cur.CalculateHash() {
			return fmt.Errorf("hash mismatch at index %d", cur.Index)
		}
		target := ""
		for j := 0; j < cur.Difficulty; j++ {
			target += "0"
		}
		if target != "" && (len(cur.Hash) < cur.Difficulty || cur.Hash[:cur.Difficulty] != target) {
			return fmt.Errorf("difficulty not met at index %d", cur.Index)
		}
		if cur.Signer != "" {
			if !crypto.Verify(cur.Signer, cur.Hash, cur.Signature) {
				return fmt.Errorf("invalid signature at index %d", cur.Index)
			}
		}
		for _, t := range cur.Transactions {
			if !t.Verify() {
				return fmt.Errorf("invalid tx signature at block %d", cur.Index)
			}
			if err := st.ApplyTx(t.From, t.To, t.Amount, t.Nonce); err != nil {
				return fmt.Errorf("tx validation failed at block %d: %v", cur.Index, err)
			}
		}
	}
	return nil
}
