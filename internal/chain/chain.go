package chain

import (
	"errors"

	"github.com/docufank/docufank.chain/internal/block"
)

type Chain struct {
	Blocks []block.Block `json:"blocks"`
}

func New() *Chain {
	genesis := block.New(0, "0", "genesis", 0)
	return &Chain{Blocks: []block.Block{genesis}}
}

func (c *Chain) Add(docHash string) block.Block {
	prev := c.Blocks[len(c.Blocks)-1]
	b := block.New(len(c.Blocks), prev.Hash, docHash, 0)
	c.Blocks = append(c.Blocks, b)
	return b
}

func (c *Chain) Validate() error {
	for i := 1; i < len(c.Blocks); i++ {
		cur := c.Blocks[i]
		prev := c.Blocks[i-1]
		if cur.PrevHash != prev.Hash {
			return errors.New("prev hash mismatch at index " + string(rune(cur.Index)))
		}
		if cur.Hash != cur.CalculateHash() {
			return errors.New("hash mismatch at index " + string(rune(cur.Index)))
		}
	}
	return nil
}
