package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/doc"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/tx"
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

func loadChain() *chain.Chain {
	c, err := storage.Load(chainFile)
	if err != nil {
		return chain.New()
	}
	return c
}

func buildState(c *chain.Chain) *state.State {
	st := state.New()
	for i := 1; i < len(c.Blocks); i++ {
		for _, t := range c.Blocks[i].Transactions {
			st.ApplyTx(t.From, t.To, t.Amount, t.Nonce)
		}
	}
	return st
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: docufank <keygen|add|verify|list|balance|tx|state> [args]")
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

	case "balance":
		if len(os.Args) < 3 {
			fmt.Println("Usage: docufank balance <address>")
			return
		}
		c := loadChain()
		st := buildState(c)
		fmt.Printf("Balance of %s: %d\n", os.Args[2], st.Balance(os.Args[2]))

	case "state":
		c := loadChain()
		st := buildState(c)
		for addr, acc := range st.Accounts {
			fmt.Printf("%s balance=%d nonce=%d\n", addr, acc.Balance, acc.Nonce)
		}

	case "tx":
		// docufank tx <to> <amount>
		if len(os.Args) < 4 {
			fmt.Println("Usage: docufank tx <to> <amount>")
			return
		}
		amount, err := strconv.ParseInt(os.Args[3], 10, 64)
		if err != nil || amount <= 0 {
			fmt.Println("Error: invalid amount")
			return
		}
		kp, err := loadKey()
		if err != nil {
			fmt.Println("Error: keypair not found. Run 'docufank keygen' first.")
			return
		}
		c := loadChain()
		st := buildState(c)
		t := tx.Transaction{
			From:   kp.Public,
			To:     os.Args[2],
			Amount: amount,
			Nonce:  st.Nonce(kp.Public),
		}
		if err := t.Sign(kp.Private); err != nil {
			fmt.Println("Error:", err)
			return
		}
		// tambah ke blok baru
		prev := c.Blocks[len(c.Blocks)-1]
		b := block.New(len(c.Blocks), prev.Hash, "", chain.DefaultDifficulty)
		b.Transactions = []tx.Transaction{t}
		b.Signer = kp.Public
		b.Mine()
		sig, err := crypto.Sign(kp.Private, b.Hash)
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		b.Signature = sig
		c.Blocks = append(c.Blocks, b)
		if err := storage.Save(chainFile, c); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Tx recorded at block #%d\n", b.Index)

	default:
		c := loadChain()
		switch os.Args[1] {
		case "add":
			if len(os.Args) < 3 {
				fmt.Println("Usage: docufank add <file> [--sign] [--difficulty N]")
				return
			}
			docPath := os.Args[2]
			sign := false
			difficulty := chain.DefaultDifficulty
			for i := 3; i < len(os.Args); i++ {
				if os.Args[i] == "--sign" {
					sign = true
				}
				if os.Args[i] == "--difficulty" && i+1 < len(os.Args) {
					n, err := strconv.Atoi(os.Args[i+1])
					if err != nil || n < 0 {
						fmt.Println("Error: invalid difficulty")
						return
					}
					difficulty = n
					i++
				}
			}
			h, err := doc.HashFile(docPath)
			if err != nil {
				fmt.Println("Error:", err)
				return
			}
			for _, b := range c.Blocks {
				if b.DocHash == h {
					fmt.Printf("Document already recorded at block #%d\n", b.Index)
					return
				}
			}
			if sign {
				kp, err := loadKey()
				if err != nil {
					fmt.Println("Error: keypair not found. Run 'docufank keygen' first.")
					return
				}
				b, err := c.AddSigned(h, kp.Private, difficulty)
				if err != nil {
					fmt.Println("Error:", err)
					return
				}
				if err := storage.Save(chainFile, c); err != nil {
					fmt.Println("Error:", err)
					return
				}
				fmt.Printf("Recorded doc hash %s at block #%d (difficulty %d, nonce %d)\n", h, b.Index, b.Difficulty, b.Nonce)
				fmt.Printf("Signed by %s\n", b.Signer)
			} else {
				b := c.AddDifficulty(h, difficulty)
				if err := storage.Save(chainFile, c); err != nil {
					fmt.Println("Error:", err)
					return
				}
				fmt.Printf("Recorded doc hash %s at block #%d (difficulty %d, nonce %d)\n", h, b.Index, b.Difficulty, b.Nonce)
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
				fmt.Printf("#%d %s %s (diff %d, nonce %d, txs %d)\n", b.Index, b.Hash, b.DocHash, b.Difficulty, b.Nonce, len(b.Transactions))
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
