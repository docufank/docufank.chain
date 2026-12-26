package main

import (
	"fmt"
	"math"
	"os"

	"github.com/docufank/docufank.chain/internal/storage"
)

const chainV2File = "chain-v2.json"

const founderV2Address = "df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f"

// runV2Init membuat database V2 baru dari Genesis.
// Database yang sudah ada tidak akan ditimpa.
func runV2Init() {
	db, err := storage.InitializeV2(chainV2File)
	if err != nil {
		if err == storage.ErrV2FileExists {
			fmt.Println("Database V2 sudah ada. Tidak ada saldo yang ditambahkan ulang.")
			fmt.Println("Gunakan: docufank balance-v2", founderV2Address)
			return
		}

		fmt.Println("Gagal menginisialisasi database V2:", err)
		return
	}

	fmt.Println("Genesis V2 berhasil dibuat.")
	fmt.Println("Database       :", chainV2File)
	fmt.Println("Genesis hash   :", db.GenesisHash)
	fmt.Println("Founder address:", founderV2Address)
	fmt.Println("Total issued   :", db.TotalIssued, "duf")
	fmt.Println("Mining issued  :", db.TotalMiningIssued, "duf")
	fmt.Println("UTXO count     :", len(db.UTXOs))
	fmt.Println()
	fmt.Println("Periksa saldo dengan:")
	fmt.Println("go run ./cmd/docufank balance-v2", founderV2Address)
}

// runV2Balance membaca saldo dari UTXO database V2.
func runV2Balance(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: docufank balance-v2 <address>")
		return
	}

	address := args[0]

	db, _, err := storage.LoadV2Verified(
		chainV2File,
		storage.ConsensusDifficultyRuleV2,
	)
	if err != nil {
		fmt.Println("Gagal membaca database V2:", err)
		return
	}

	var total int64
	var count int

	for _, entry := range db.UTXOs {
		if entry.Output.Address != address {
			continue
		}

		if entry.Output.Value > 0 && total > math.MaxInt64-entry.Output.Value {
			fmt.Println("Error: saldo melebihi kapasitas int64")
			return
		}

		total += entry.Output.Value
		count++
	}

	fmt.Println()
	fmt.Println("DOCUFANK V2 WALLET BALANCE")
	fmt.Println("========================================")
	fmt.Println("Address      :", address)
	fmt.Printf("Balance      : %d.%08d DOCU\n", total/100000000, total%100000000)
	fmt.Println("Balance (duf):", total)
	fmt.Println("UTXO count   :", count)
	fmt.Println("Block height :", db.Blocks[len(db.Blocks)-1].Height)
	fmt.Println("Database     :", chainV2File)
	fmt.Println("========================================")

	if address == founderV2Address && total == 700000000000000 {
		fmt.Println("STATUS: Founder Genesis allocation 7,000,000 DOCU terverifikasi.")
	}
}

func v2CommandExists() bool {
	_, err := os.Stat(chainV2File)
	return err == nil
}
