package main

import (
	"fmt"
	"os"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/doc"
	"github.com/docufank/docufank.chain/internal/storage"
)

const chainFile = "chain.json"

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: docufank <add|verify|list> [file]")
		return
	}

	c, err := storage.Load(chainFile)
	if err != nil {
		c = chain.New()
	}

	switch os.Args[1] {
	case "add":
		if len(os.Args) < 3 {
			fmt.Println("Usage: docufank add <file>")
			return
		}
		h, err := doc.HashFile(os.Args[2])
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		b := c.Add(h)
		if err := storage.Save(chainFile, c); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Recorded doc hash %s at block #%d\n", h, b.Index)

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
		for _, b := range c.Blocks {
			if b.DocHash == h {
				fmt.Printf("Found at block #%d, timestamp %d\n", b.Index, b.Timestamp)
				return
			}
		}
		fmt.Println("Not found on chain")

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
