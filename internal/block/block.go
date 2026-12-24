package block

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/tx"
)

const (
	// MaxDifficulty adalah batas difficulty untuk mining melalui API baru.
	// Nilai ini merupakan kebijakan operasional sementara.
	MaxDifficulty = 6
)

type Block struct {
	Index        int              `json:"index"`
	Timestamp    int64            `json:"timestamp"`
	PrevHash     string           `json:"prev_hash"`
	Hash         string           `json:"hash"`
	DocHash      string           `json:"doc_hash"`
	Nonce        int              `json:"nonce"`
	Difficulty   int              `json:"difficulty"`
	Signer       string           `json:"signer,omitempty"`
	Signature    string           `json:"signature,omitempty"`
	Transactions []tx.Transaction `json:"transactions,omitempty"`
}

// New mempertahankan API lama.
// Untuk mendapatkan informasi error, gunakan NewChecked.
func New(index int, prevHash, docHash string, difficulty int) Block {
	b, err := NewChecked(index, prevHash, docHash, difficulty)
	if err != nil {
		return Block{}
	}
	return b
}

// NewChecked membuat dan menambang block dengan validasi difficulty.
func NewChecked(index int, prevHash, docHash string, difficulty int) (Block, error) {
	if index < 0 {
		return Block{}, fmt.Errorf("block index cannot be negative")
	}

	b := Block{
		Index:      index,
		Timestamp:  time.Now().Unix(),
		PrevHash:   prevHash,
		DocHash:    docHash,
		Difficulty: difficulty,
	}

	if err := b.MineChecked(); err != nil {
		return Block{}, err
	}

	return b, nil
}

// CalculateHash mempertahankan algoritma hash lama.
// Jangan mengubah susunan record tanpa migrasi konsensus.
func (b Block) CalculateHash() string {
	var txHashes strings.Builder

	for _, t := range b.Transactions {
		txHashes.WriteString(t.Hash())
	}

	record := fmt.Sprintf(
		"%d%d%s%s%d%d%s%s",
		b.Index,
		b.Timestamp,
		b.PrevHash,
		b.DocHash,
		b.Nonce,
		b.Difficulty,
		b.Signer,
		txHashes.String(),
	)

	h := sha256.Sum256([]byte(record))
	return hex.EncodeToString(h[:])
}

// Mine mempertahankan API lama.
// Untuk mendapatkan informasi error, gunakan MineChecked.
func (b *Block) Mine() {
	_ = b.MineChecked()
}

// MineChecked melakukan proof-of-work dengan batas difficulty
// dan pemeriksaan overflow nonce.
func (b *Block) MineChecked() error {
	if b == nil {
		return fmt.Errorf("block is nil")
	}

	if b.Difficulty < 0 || b.Difficulty > MaxDifficulty {
		return fmt.Errorf(
			"difficulty must be between 0 and %d",
			MaxDifficulty,
		)
	}

	target := strings.Repeat("0", b.Difficulty)

	for {
		b.Hash = b.CalculateHash()

		if strings.HasPrefix(b.Hash, target) {
			return nil
		}

		if b.Nonce == math.MaxInt {
			b.Hash = ""
			return fmt.Errorf("nonce overflow")
		}

		b.Nonce++
	}
}

// ValidateProofOfWork memeriksa hash dan proof-of-work block.
func (b Block) ValidateProofOfWork() error {
	if b.Difficulty < 0 || b.Difficulty > MaxDifficulty {
		return fmt.Errorf("invalid difficulty: %d", b.Difficulty)
	}

	if len(b.Hash) != sha256.Size*2 {
		return fmt.Errorf("invalid block hash length")
	}

	if b.Hash != b.CalculateHash() {
		return fmt.Errorf("block hash mismatch")
	}

	target := strings.Repeat("0", b.Difficulty)

	if !strings.HasPrefix(b.Hash, target) {
		return fmt.Errorf("invalid proof of work")
	}

	return nil
}
