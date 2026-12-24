package chain

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/crypto"
)

const DefaultDifficulty = 2

type Chain struct {
	Blocks []block.Block `json:"blocks"`
}

func New() *Chain {
	genesis := block.New(0, "0", "genesis", DefaultDifficulty)
	return &Chain{Blocks: []block.Block{genesis}}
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

func (c *Chain) Validate() error {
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
	}
	return nil
}
