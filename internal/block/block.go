package block

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/tx"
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

func New(index int, prevHash, docHash string, difficulty int) Block {
	b := Block{
		Index:      index,
		Timestamp:  time.Now().Unix(),
		PrevHash:   prevHash,
		DocHash:    docHash,
		Difficulty: difficulty,
	}
	b.Mine()
	return b
}

func (b Block) CalculateHash() string {
	txHashes := ""
	for _, t := range b.Transactions {
		txHashes += t.Hash()
	}
	record := fmt.Sprintf("%d%d%s%s%d%d%s%s",
		b.Index, b.Timestamp, b.PrevHash, b.DocHash, b.Nonce, b.Difficulty, b.Signer, txHashes)
	h := sha256.Sum256([]byte(record))
	return hex.EncodeToString(h[:])
}

func (b *Block) Mine() {
	target := strings.Repeat("0", b.Difficulty)
	for {
		b.Hash = b.CalculateHash()
		if strings.HasPrefix(b.Hash, target) {
			return
		}
		b.Nonce++
	}
}
