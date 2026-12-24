package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/doc"
	"github.com/docufank/docufank.chain/internal/storage"
)

const (
	chainFile = "chain.json"
	keyFile   = "keypair.json"
)

func loadKey() (crypto.KeyPair, error) {
	data, err := os.ReadFile(keyFile)
	if err != nil {
		return crypto.KeyPair{}, err
	}
	var kp crypto.KeyPair
	if err := json.Unmarshal(data, &kp); err != nil {
		return crypto.KeyPair{}, err
	}
	return kp, nil
}

func saveKey(kp crypto.KeyPair) error {
	data, err := json.MarshalIndent(kp, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(keyFile, data, 0600)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: docufank <keygen|add|verify|list> [file]")
		return
	}

	switch os.Args[1] {
	case "keygen":
		kp, err := crypto.GenerateKeyPair()
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		if err := saveKey(kp); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Keypair saved to %s\n", keyFile)
		fmt.Printf("Public: %s\n", kp.Public)

	default:
		c, err := storage.Load(chainFile)
		if err != nil {
			c = chain.New()
		}

		switch os.Args[1] {
		case "add":
			if len(os.Args) < 3 {
				fmt.Println("Usage: docufank add <file> [--sign]")
				return
			}
			docPath := os.Args[2]
			sign := len(os.Args) > 3 && os.Args[3] == "--sign"

			h, err := doc.HashFile(docPath)
			if err != nil {
				fmt.Println("Error:", err)
				return
			}

			// Tolak duplikat: jika doc hash sudah tercatat, jangan tambah blok baru.
			for _, b := range c.Blocks {
				if b.DocHash == h {
					fmt.Printf("Document already recorded at block #%d\n", b.Index)
					return
				}
			}

			var b block.Block
			if sign {
				kp, err := loadKey()
				if err != nil {
					fmt.Println("Error: keypair not found. Run 'docufank keygen' first.")
					return
				}
				prev := c.Blocks[len(c.Blocks)-1]
				tmp := block.New(len(c.Blocks), prev.Hash, h, 0)
				tmp.Signer = kp.Public
				tmp.Hash = tmp.CalculateHash()
				sig, err := crypto.Sign(kp.Private, tmp.Hash)
				if err != nil {
					fmt.Println("Error:", err)
					return
				}
				b = c.AddSigned(h, kp.Public, sig)
			} else {
				b = c.Add(h)
			}

			if err := storage.Save(chainFile, c); err != nil {
				fmt.Println("Error:", err)
				return
			}
			fmt.Printf("Recorded doc hash %s at block #%d\n", h, b.Index)
			if b.Signer != "" {
				fmt.Printf("Signed by %s\n", b.Signer)
			}

		case "verify":
			if len(os.Args) < 3 {
				fmt.Println("Usage: docufank verify <file>")
				return
			}
			h, err := doc.HashFile(os.Args[2])
			if err != nil {
				fmt.Println("Error:", err)
				return
			}
			found := false
			for _, b := range c.Blocks {
				if b.DocHash == h {
					found = true
					fmt.Printf("Found at block #%d, timestamp %d\n", b.Index, b.Timestamp)
					if b.Signer != "" {
						fmt.Printf("  Signer: %s\n", b.Signer)
					}
				}
			}
			if !found {
				fmt.Println("Not found on chain")
			}

		case "list":
			for _, b := range c.Blocks {
				fmt.Printf("#%d %s %s\n", b.Index, b.Hash, b.DocHash)
			}
			if err := c.Validate(); err != nil {
				fmt.Println("Chain invalid:", err)
			} else {
				fmt.Println("Chain valid")
			}

		default:
			fmt.Println("Unknown command")
		}
	}
}
