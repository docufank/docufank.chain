package chain

import (
	"fmt"
	"time"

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
	copiedAlloc := make(map[string]int64, len(alloc))
	for addr, amount := range alloc {
		copiedAlloc[addr] = amount
	}

	genesis := block.New(0, "0", "genesis", DefaultDifficulty)

	return &Chain{
		Blocks: []block.Block{genesis},
		Alloc:  copiedAlloc,
	}
}

// Add mempertahankan API lama.
func (c *Chain) Add(docHash string) block.Block {
	return c.AddDifficulty(docHash, DefaultDifficulty)
}

// AddDifficulty mempertahankan API lama.
// Untuk mendapatkan error, gunakan AddDifficultyChecked.
func (c *Chain) AddDifficulty(docHash string, difficulty int) block.Block {
	b, err := c.AddDifficultyChecked(docHash, difficulty)
	if err != nil {
		return block.Block{}
	}
	return b
}

// AddDifficultyChecked menambahkan block dengan pemeriksaan error.
func (c *Chain) AddDifficultyChecked(docHash string, difficulty int) (block.Block, error) {
	if c == nil {
		return block.Block{}, fmt.Errorf("chain is nil")
	}

	if len(c.Blocks) == 0 {
		return block.Block{}, fmt.Errorf("chain is empty")
	}

	prev := c.Blocks[len(c.Blocks)-1]

	b, err := block.NewChecked(
		len(c.Blocks),
		prev.Hash,
		docHash,
		difficulty,
	)
	if err != nil {
		return block.Block{}, err
	}

	c.Blocks = append(c.Blocks, b)
	return b, nil
}

// AddSigned mempertahankan API lama dan menambahkan signature Ed25519.
func (c *Chain) AddSigned(docHash, privateKeyHex string, difficulty int) (block.Block, error) {
	if c == nil {
		return block.Block{}, fmt.Errorf("chain is nil")
	}

	if len(c.Blocks) == 0 {
		return block.Block{}, fmt.Errorf("chain is empty")
	}

	kp, err := crypto.KeyPairFromPrivate(privateKeyHex)
	if err != nil {
		return block.Block{}, fmt.Errorf("invalid private key: %w", err)
	}

	prev := c.Blocks[len(c.Blocks)-1]

	b, err := block.NewChecked(
		len(c.Blocks),
		prev.Hash,
		docHash,
		difficulty,
	)
	if err != nil {
		return block.Block{}, err
	}

	// Signature tidak masuk ke CalculateHash().
	// Signer harus ditentukan sebelum mining final.
	b.Signer = kp.Public

	if err := b.MineChecked(); err != nil {
		return block.Block{}, err
	}

	signature, err := crypto.Sign(privateKeyHex, b.Hash)
	if err != nil {
		return block.Block{}, err
	}

	b.Signature = signature

	c.Blocks = append(c.Blocks, b)
	return b, nil
}

// MineFromMempool membuat block dari transaksi yang menunggu.
// Chain dan mempool hanya diubah setelah semua transaksi lolos validasi
// dan mining berhasil.
func (c *Chain) MineFromMempool(
	m *mempool.Mempool,
	st *state.State,
	difficulty int,
) (block.Block, error) {
	if c == nil {
		return block.Block{}, fmt.Errorf("chain is nil")
	}

	if m == nil {
		return block.Block{}, fmt.Errorf("mempool is nil")
	}

	if st == nil {
		return block.Block{}, fmt.Errorf("state is nil")
	}

	if len(c.Blocks) == 0 {
		return block.Block{}, fmt.Errorf("chain is empty")
	}

	if difficulty < 0 || difficulty > block.MaxDifficulty {
		return block.Block{}, fmt.Errorf("invalid difficulty: %d", difficulty)
	}

	txs := m.Sorted()
	if len(txs) == 0 {
		return block.Block{}, fmt.Errorf("mempool empty")
	}

	// Validasi transaksi terhadap salinan state.
	candidateState := st.Clone()

	for i, transaction := range txs {
		if !transaction.Verify() {
			return block.Block{}, fmt.Errorf(
				"invalid transaction signature at position %d",
				i,
			)
		}

		if err := candidateState.ApplyTx(
			transaction.From,
			transaction.To,
			transaction.Amount,
			transaction.Nonce,
		); err != nil {
			return block.Block{}, fmt.Errorf(
				"transaction validation failed at position %d: %w",
				i,
				err,
			)
		}
	}

	prev := c.Blocks[len(c.Blocks)-1]

	// Transaksi dipasang sebelum mining agar seluruh transaksi
	// menjadi bagian dari hash block.
	b := block.Block{
		Index:        len(c.Blocks),
		Timestamp:    time.Now().Unix(),
		PrevHash:     prev.Hash,
		DocHash:      "",
		Difficulty:   difficulty,
		Transactions: txs,
	}

	if err := b.MineChecked(); err != nil {
		return block.Block{}, err
	}

	if err := b.ValidateProofOfWork(); err != nil {
		return block.Block{}, err
	}

	// Commit hanya setelah seluruh proses berhasil.
	c.Blocks = append(c.Blocks, b)
	m.Drain()

	return b, nil
}

// copyAccounts mempertahankan helper internal lama.
func copyAccounts(src map[string]state.Account) map[string]state.Account {
	dst := make(map[string]state.Account, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

// Validate memeriksa integritas genesis, urutan block,
// proof-of-work, signature, dan seluruh transaksi.
func (c *Chain) Validate() error {
	if c == nil {
		return fmt.Errorf("chain is nil")
	}

	if len(c.Blocks) == 0 {
		return fmt.Errorf("chain is empty")
	}

	// Validasi alokasi genesis.
	st := state.New()

	if err := st.ApplyGenesisChecked(c.Alloc); err != nil {
		return fmt.Errorf("invalid genesis allocation: %w", err)
	}

	// Validasi genesis.
	genesis := c.Blocks[0]

	if genesis.Index != 0 {
		return fmt.Errorf("invalid genesis index")
	}

	if genesis.PrevHash != "0" {
		return fmt.Errorf("invalid genesis previous hash")
	}

	if genesis.DocHash != "genesis" {
		return fmt.Errorf("invalid genesis document hash")
	}

	if len(genesis.Transactions) != 0 {
		return fmt.Errorf("genesis cannot contain transactions")
	}

	if genesis.Signer != "" || genesis.Signature != "" {
		return fmt.Errorf("genesis cannot contain signer or signature")
	}

	if genesis.Timestamp <= 0 {
		return fmt.Errorf("invalid genesis timestamp")
	}

	if err := genesis.ValidateProofOfWork(); err != nil {
		return fmt.Errorf("invalid genesis block: %w", err)
	}

	// Validasi block berikutnya.
	for i := 1; i < len(c.Blocks); i++ {
		cur := c.Blocks[i]
		prev := c.Blocks[i-1]

		if cur.Index != i {
			return fmt.Errorf(
				"invalid block index at position %d: got %d",
				i,
				cur.Index,
			)
		}

		if cur.Timestamp <= 0 {
			return fmt.Errorf("invalid timestamp at index %d", i)
		}

		if cur.PrevHash != prev.Hash {
			return fmt.Errorf("prev hash mismatch at index %d", i)
		}

		if err := cur.ValidateProofOfWork(); err != nil {
			return fmt.Errorf("invalid block at index %d: %w", i, err)
		}

		if cur.Signer == "" {
			if cur.Signature != "" {
				return fmt.Errorf("signature without signer at index %d", i)
			}
		} else {
			if !crypto.Verify(cur.Signer, cur.Hash, cur.Signature) {
				return fmt.Errorf("invalid signature at index %d", i)
			}
		}

		for txIndex, transaction := range cur.Transactions {
			if !transaction.Verify() {
				return fmt.Errorf(
					"invalid transaction signature at block %d position %d",
					i,
					txIndex,
				)
			}

			if err := st.ApplyTx(
				transaction.From,
				transaction.To,
				transaction.Amount,
				transaction.Nonce,
			); err != nil {
				return fmt.Errorf(
					"transaction validation failed at block %d position %d: %w",
					i,
					txIndex,
					err,
				)
			}
		}
	}

	return nil
}
