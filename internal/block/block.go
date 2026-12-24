package block

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

type Block struct {
	Index     int    `json:"index"`
	Timestamp int64  `json:"timestamp"`
	PrevHash  string `json:"prev_hash"`
	Hash      string `json:"hash"`
	DocHash   string `json:"doc_hash"`
	Nonce     int    `json:"nonce"`
	Signer    string `json:"signer,omitempty"`
	Signature string `json:"signature,omitempty"`
}

func New(index int, prevHash, docHash string, nonce int) Block {
	b := Block{
		Index:     index,
		Timestamp: time.Now().Unix(),
		PrevHash:  prevHash,
		DocHash:   docHash,
		Nonce:     nonce,
	}
	b.Hash = b.CalculateHash()
	return b
}

func (b Block) CalculateHash() string {
	record := fmt.Sprintf("%d%d%s%s%d%s", b.Index, b.Timestamp, b.PrevHash, b.DocHash, b.Nonce, b.Signer)
	h := sha256.Sum256([]byte(record))
	return hex.EncodeToString(h[:])
}
