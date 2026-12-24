package chain

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/crypto"
)

type Chain struct {
	Blocks []block.Block `json:"blocks"`
}

func New() *Chain {
	genesis := block.New(0, "0", "genesis", 0)
	return &Chain{Blocks: []block.Block{genesis}}
}

// Add menambah blok tanpa tanda tangan (kompatibel dengan pemakaian lama).
func (c *Chain) Add(docHash string) block.Block {
	return c.AddSigned(docHash, "", "")
}

// AddSigned menambah blok dengan signer dan signature.
func (c *Chain) AddSigned(docHash, signer, signature string) block.Block {
	prev := c.Blocks[len(c.Blocks)-1]
	b := block.New(len(c.Blocks), prev.Hash, docHash, 0)
	b.Signer = signer
	b.Signature = signature
	b.Hash = b.CalculateHash()
	c.Blocks = append(c.Blocks, b)
	return b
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
		if cur.Signer != "" {
			if !crypto.Verify(cur.Signer, cur.Hash, cur.Signature) {
				return fmt.Errorf("invalid signature at index %d", cur.Index)
			}
		}
	}
	return nil
}
