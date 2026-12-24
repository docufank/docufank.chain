package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/docufank/docufank.chain/internal/chain"
)

// Save menyimpan blockchain menggunakan atomic replacement.
// File sementara dibuat pada direktori yang sama agar proses rename
// tidak berpindah filesystem.
func Save(path string, c *chain.Chain) error {
	if path == "" {
		return fmt.Errorf("storage path cannot be empty")
	}

	if c == nil {
		return fmt.Errorf("chain is nil")
	}

	if len(c.Blocks) == 0 {
		return fmt.Errorf("cannot save an empty chain")
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal chain: %w", err)
	}

	dir := filepath.Dir(path)
	base := filepath.Base(path)

	temp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}

	tempPath := temp.Name()
	defer os.Remove(tempPath)

	// File blockchain hanya dapat dibaca/ditulis oleh pemiliknya
	// pada sistem yang mendukung permission Unix.
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return fmt.Errorf("set temporary file permissions: %w", err)
	}

	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}

	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}

	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}

	// Mengganti file tujuan setelah file sementara selesai ditulis.
	// Jika rename gagal, file tujuan lama tidak sengaja dihapus.
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace blockchain file: %w", err)
	}

	return nil
}

// Load membaca blockchain dari file JSON.
// Validasi konsensus lengkap dilakukan melalui Chain.Validate()
// setelah aturan validasi historis dipastikan kompatibel.
func Load(path string) (*chain.Chain, error) {
	if path == "" {
		return nil, fmt.Errorf("storage path cannot be empty")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read blockchain file: %w", err)
	}

	var c chain.Chain

	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("decode blockchain JSON: %w", err)
	}

	if len(c.Blocks) == 0 {
		return nil, fmt.Errorf("blockchain file contains no blocks")
	}

	return &c, nil
}
