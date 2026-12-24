package utxoblock

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/utxo"
)

const (
	BlockV2Version uint32 = 2

	// Difficulty prototipe dihitung dari jumlah karakter
	// hexadecimal nol di depan hash.
	MaxBlockV2Difficulty uint8 = 64
)

var (
	ErrInvalidBlockV2Hash = errors.New("invalid block v2 hash")
	ErrInvalidDifficulty  = errors.New("invalid block v2 difficulty")
)

// BlockV2 adalah format blok baru berbasis transaksi UTXO.
// Tipe ini terpisah dari blockchain legacy.
type BlockV2 struct {
	Version      uint32             `json:"version"`
	Height       uint64             `json:"height"`
	Timestamp    int64              `json:"timestamp"`
	PreviousHash string             `json:"previous_hash"`
	MerkleRoot   string             `json:"merkle_root"`
	Transactions []utxo.Transaction `json:"transactions"`
	Nonce        uint64             `json:"nonce"`
	Difficulty   uint8              `json:"difficulty"`
	Hash         string             `json:"hash"`
}

// NewBlockV2 membuat blok V2 baru.
// Blok belum ditambang sampai Mine() dipanggil.
func NewBlockV2(
	height uint64,
	previousHash string,
	transactions []utxo.Transaction,
	difficulty uint8,
) (*BlockV2, error) {
	if !isValidHash(previousHash) {
		return nil, fmt.Errorf(
			"%w: previous hash",
			ErrInvalidBlockV2Hash,
		)
	}

	if difficulty > MaxBlockV2Difficulty {
		return nil, ErrInvalidDifficulty
	}

	txCopy := make([]utxo.Transaction, len(transactions))
	copy(txCopy, transactions)

	return &BlockV2{
		Version:      BlockV2Version,
		Height:       height,
		Timestamp:    time.Now().Unix(),
		PreviousHash: strings.ToLower(previousHash),
		Transactions: txCopy,
		Difficulty:   difficulty,
	}, nil
}

// CalculateMerkleRoot menghitung Merkle Root dari ID transaksi.
//
// Aturan:
// - ID transaksi menjadi leaf.
// - Jika jumlah hash ganjil, hash terakhir diduplikasi.
// - Hash parent menggunakan double SHA-256.
// - Blok kosong menggunakan 64 karakter nol.
func (b BlockV2) CalculateMerkleRoot() (string, error) {
	if len(b.Transactions) == 0 {
		return strings.Repeat("0", 64), nil
	}

	hashes := make([][]byte, 0, len(b.Transactions))

	for i, transaction := range b.Transactions {
		txID, err := transaction.ID()
		if err != nil {
			return "", fmt.Errorf(
				"failed to calculate transaction ID at index %d: %w",
				i,
				err,
			)
		}

		decoded, err := hex.DecodeString(txID)
		if err != nil || len(decoded) != sha256.Size {
			return "", fmt.Errorf(
				"invalid transaction ID at index %d",
				i,
			)
		}

		hashes = append(hashes, decoded)
	}

	for len(hashes) > 1 {
		if len(hashes)%2 != 0 {
			last := append(
				[]byte(nil),
				hashes[len(hashes)-1]...,
			)
			hashes = append(hashes, last)
		}

		nextLevel := make([][]byte, 0, len(hashes)/2)

		for i := 0; i < len(hashes); i += 2 {
			combined := make([]byte, 0, sha256.Size*2)
			combined = append(combined, hashes[i]...)
			combined = append(combined, hashes[i+1]...)

			nextLevel = append(
				nextLevel,
				doubleSHA256(combined),
			)
		}

		hashes = nextLevel
	}

	return hex.EncodeToString(hashes[0]), nil
}

// CalculateHash menghitung hash header blok V2.
// Menggunakan serialisasi binary fixed-width dan double SHA-256.
func (b BlockV2) CalculateHash() string {
	hash, err := b.calculateHeaderHash()
	if err != nil {
		return ""
	}

	return hex.EncodeToString(hash)
}

// calculateHeaderHash membuat hash dari seluruh field header
// kecuali Hash itu sendiri.
func (b BlockV2) calculateHeaderHash() ([]byte, error) {
	if !isValidHash(b.PreviousHash) {
		return nil, fmt.Errorf(
			"%w: previous hash",
			ErrInvalidBlockV2Hash,
		)
	}

	if !isValidHash(b.MerkleRoot) {
		return nil, fmt.Errorf(
			"%w: merkle root",
			ErrInvalidBlockV2Hash,
		)
	}

	if b.Difficulty > MaxBlockV2Difficulty {
		return nil, ErrInvalidDifficulty
	}

	previousHash, err := hex.DecodeString(b.PreviousHash)
	if err != nil {
		return nil, fmt.Errorf("decode previous hash: %w", err)
	}

	merkleRoot, err := hex.DecodeString(b.MerkleRoot)
	if err != nil {
		return nil, fmt.Errorf("decode merkle root: %w", err)
	}

	var header bytes.Buffer

	if err := binary.Write(
		&header,
		binary.BigEndian,
		b.Version,
	); err != nil {
		return nil, err
	}

	if err := binary.Write(
		&header,
		binary.BigEndian,
		b.Height,
	); err != nil {
		return nil, err
	}

	if err := binary.Write(
		&header,
		binary.BigEndian,
		b.Timestamp,
	); err != nil {
		return nil, err
	}

	header.Write(previousHash)
	header.Write(merkleRoot)

	if err := binary.Write(
		&header,
		binary.BigEndian,
		b.Nonce,
	); err != nil {
		return nil, err
	}

	if err := header.WriteByte(b.Difficulty); err != nil {
		return nil, err
	}

	return doubleSHA256(header.Bytes()), nil
}

// Mine mencari nonce yang menghasilkan hash dengan prefix nol
// sesuai nilai Difficulty.
func (b *BlockV2) Mine() error {
	if b == nil {
		return errors.New("block v2 is nil")
	}

	if b.Difficulty > MaxBlockV2Difficulty {
		return ErrInvalidDifficulty
	}

	if !isValidHash(b.PreviousHash) {
		return fmt.Errorf(
			"%w: previous hash",
			ErrInvalidBlockV2Hash,
		)
	}

	merkleRoot, err := b.CalculateMerkleRoot()
	if err != nil {
		return err
	}

	b.MerkleRoot = merkleRoot
	b.Hash = ""

	targetPrefix := strings.Repeat("0", int(b.Difficulty))

	for {
		hash := b.CalculateHash()
		if hash == "" {
			return errors.New("failed to calculate block v2 hash")
		}

		if strings.HasPrefix(hash, targetPrefix) {
			b.Hash = hash
			return nil
		}

		if b.Nonce == ^uint64(0) {
			return errors.New("block v2 nonce exhausted")
		}

		b.Nonce++
	}
}

// ValidateProofOfWork memeriksa:
// - difficulty;
// - previous hash;
// - Merkle Root terhadap transaksi;
// - hash header;
// - persyaratan Proof of Work.
func (b BlockV2) ValidateProofOfWork() error {
	if b.Difficulty > MaxBlockV2Difficulty {
		return ErrInvalidDifficulty
	}

	if !isValidHash(b.PreviousHash) {
		return fmt.Errorf(
			"%w: previous hash",
			ErrInvalidBlockV2Hash,
		)
	}

	if !isValidHash(b.Hash) {
		return fmt.Errorf(
			"%w: block hash",
			ErrInvalidBlockV2Hash,
		)
	}

	expectedMerkleRoot, err := b.CalculateMerkleRoot()
	if err != nil {
		return fmt.Errorf("calculate merkle root: %w", err)
	}

	if !strings.EqualFold(b.MerkleRoot, expectedMerkleRoot) {
		return errors.New("block v2 merkle root does not match transactions")
	}

	expectedHash := b.CalculateHash()
	if expectedHash == "" {
		return errors.New("failed to calculate expected block v2 hash")
	}

	if !strings.EqualFold(b.Hash, expectedHash) {
		return errors.New("block v2 hash does not match header")
	}

	targetPrefix := strings.Repeat("0", int(b.Difficulty))

	if !strings.HasPrefix(
		strings.ToLower(b.Hash),
		targetPrefix,
	) {
		return errors.New("block v2 proof of work is insufficient")
	}

	return nil
}

// isValidHash memastikan string merupakan hash SHA-256 hexadecimal.
func isValidHash(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}

	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

// doubleSHA256 menghitung SHA256(SHA256(data)).
func doubleSHA256(data []byte) []byte {
	first := sha256.Sum256(data)
	second := sha256.Sum256(first[:])

	result := make([]byte, sha256.Size)
	copy(result, second[:])

	return result
}
