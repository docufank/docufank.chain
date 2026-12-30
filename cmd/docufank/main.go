package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/doc"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/p2p"
	"github.com/docufank/docufank.chain/internal/rpc"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/tx"
	"github.com/docufank/docufank.chain/internal/wallet"
)

const (
	chainFile   = "chain.json"
	walletFile  = "wallet.json"
	mempoolFile = "mempool.json"
)

func loadChain() *chain.Chain {
	c, err := storage.Load(chainFile)
	if err != nil {
		return chain.New()
	}
	return c
}

func loadMempool() *mempool.Mempool {
	data, err := os.ReadFile(mempoolFile)
	if err != nil {
		return mempool.New()
	}
	var m mempool.Mempool
	if err := json.Unmarshal(data, &m); err != nil {
		return mempool.New()
	}
	return &m
}

func saveMempool(m *mempool.Mempool) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(mempoolFile, data, 0644)
}

func loadWallet() (*wallet.Wallet, []byte, error) {
	info, err := os.Lstat(encryptedWalletFile)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("encrypted wallet is not a regular file")
	}
	password, err := readPassword("Password wallet: ")
	if err != nil {
		return nil, nil, err
	}
	w, err := wallet.LoadEncrypted(encryptedWalletFile, password)
	if err != nil {
		clearPassword(password)
		return nil, nil, err
	}
	return w, password, nil
}

func buildState(c *chain.Chain) *state.State {
	st := state.New()
	st.ApplyGenesis(c.Alloc)
	for i := 1; i < len(c.Blocks); i++ {
		for _, t := range c.Blocks[i].Transactions {
			st.ApplyTx(t.From, t.To, t.Amount, t.Nonce)
		}
	}
	return st
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: docufank <wallet|add|verify|list|balance|state|tx|mempool|mine|fund|init-v2|balance-v2|serve-v2|mine-v2|create-offline-package-v2|export-snapshot-v2|verify-snapshot-v2|offline-sign-v2|import-signed-v2|serve-mining-api-v2> [args]")
		fmt.Println("V2: init-v2 [database-path] | serve-v2 [listen-address] [seed-host:port,...] [database-path] [--tls-cert FILE --tls-key FILE --tls-ca FILE] [--tls-allowlist FILE] [--tls-revoked FILE] [--peer-store FILE] [--dns-seed DOMAIN] | mine-v2 <miner-address> [database-path] [listen-address] [seed-host:port,...] [--tls-cert FILE --tls-key FILE --tls-ca FILE --tls-allowlist FILE --tls-revoked FILE --peer-store FILE --dns-seed DOMAIN]")
		fmt.Println("Offline V2: export-snapshot-v2 <output-file> [database-path] | verify-snapshot-v2 <snapshot-file> <trusted-height> <trusted-block-hash>")
		fmt.Println("Offline package: create-offline-package-v2 <from-address> <to-address> <amount-duf> <fee-duf> <request-file> <snapshot-file> [database-path]")
		fmt.Println("Offline signing: offline-sign-v2 <request-file> <snapshot-file> <trusted-height> <trusted-block-hash> <signed-output-file> | import-signed-v2 <request-file> <signed-file> <peer-host:port[,peer...]> [database-path] [TLS flags]")
		return
	}

	switch os.Args[1] {
	case "init-v2":
		runV2Init(os.Args[2:])

	case "balance-v2":
		runV2Balance(os.Args[2:])
	case "serve-v2":
		runV2Node(os.Args[2:])
	case "mine-v2":
		runV2Mine(os.Args[2:])
	case "export-snapshot-v2":
		runV2ExportSnapshotV2(os.Args[2:])
	case "verify-snapshot-v2":
		runV2VerifySnapshotV2(os.Args[2:])
	case "create-offline-package-v2":
		runV2CreateOfflinePackage(os.Args[2:])
	case "offline-sign-v2":
		runV2OfflineSign(os.Args[2:])
	case "import-signed-v2":
		runV2ImportSigned(os.Args[2:])
	case "serve-mining-api-v2":
		runV2MiningAPI(os.Args[2:])
	case "wallet":
		handleWallet(os.Args[2:])

	case "fund":
		if len(os.Args) < 4 {
			fmt.Println("Usage: docufank fund <address> <amount>")
			return
		}
		amount, err := strconv.ParseInt(os.Args[3], 10, 64)
		if err != nil || amount <= 0 {
			fmt.Println("Error: invalid amount")
			return
		}
		c := loadChain()
		if c.Alloc == nil {
			c.Alloc = map[string]int64{}
		}
		c.Alloc[os.Args[2]] += amount
		if err := storage.Save(chainFile, c); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Funded %s with %d (total %d)\n", os.Args[2], amount, c.Alloc[os.Args[2]])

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
		if len(os.Args) < 5 {
			fmt.Println("Usage: docufank tx <from-address> <to-address> <amount>")
			return
		}
		fromAddr := os.Args[2]
		toAddr := os.Args[3]
		amount, err := strconv.ParseInt(os.Args[4], 10, 64)
		if err != nil || amount <= 0 {
			fmt.Println("Error: invalid amount")
			return
		}
		w, password, err := loadWallet()
		if err != nil {
			fmt.Println("Error membuka wallet terenkripsi:", err)
			fmt.Println("Wallet plaintext tidak digunakan otomatis. Jalankan 'docufank wallet migrate-legacy' jika perlu migrasi.")
			return
		}
		defer clearPassword(password)
		defer clearWalletPrivateKeys(w)
		acc, ok := w.ByAddress(fromAddr)
		if !ok {
			fmt.Println("Error: from address not in wallet")
			return
		}
		defer func() { acc.Private = "" }()
		c := loadChain()
		st := buildState(c)
		m := loadMempool()
		t := tx.Transaction{
			From:       acc.Address,
			FromPublic: acc.Public,
			To:         toAddr,
			Amount:     amount,
			Nonce:      st.Nonce(acc.Address),
		}
		for _, p := range m.Txs {
			if p.From == acc.Address {
				t.Nonce++
			}
		}
		if err := t.Sign(acc.Private); err != nil {
			fmt.Println("Error:", err)
			return
		}
		acc.Private = ""
		if err := m.Add(t, st); err != nil {
			fmt.Println("Error:", err)
			return
		}
		if err := saveMempool(m); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Tx added to mempool (nonce %d). Run 'docufank mine' to include it.\n", t.Nonce)

	case "serve":
		port := "8332"
		p2pPort := "18333"
		if len(os.Args) > 2 {
			port = os.Args[2]
		}
		if len(os.Args) > 3 {
			p2pPort = os.Args[3]
		}
		c := loadChain()
		m := loadMempool()
		node := p2p.NewNode(c, m, chainFile, mempoolFile)
		srv := &rpc.Server{
			Chain:       c,
			Mempool:     m,
			ChainFile:   chainFile,
			MempoolFile: mempoolFile,
			Node:        node,
		}
		go func() {
			if err := node.Listen(":" + p2pPort); err != nil {
				fmt.Println("P2P listen error:", err)
			}
		}()
		fmt.Printf("docufank RPC listening on :%s, P2P on :%s\n", port, p2pPort)
		if err := http.ListenAndServe(":"+port, srv.Handler()); err != nil {
			fmt.Println("Error:", err)
		}
	case "mempool":
		m := loadMempool()
		if len(m.Txs) == 0 {
			fmt.Println("Mempool empty")
			return
		}
		for _, t := range m.Sorted() {
			fmt.Printf("from=%s to=%s amount=%d nonce=%d\n", t.From, t.To, t.Amount, t.Nonce)
		}

	case "mine":
		c := loadChain()
		st := buildState(c)
		m := loadMempool()
		difficulty := chain.DefaultDifficulty
		if len(os.Args) > 2 {
			n, err := strconv.Atoi(os.Args[2])
			if err == nil && n >= 0 {
				difficulty = n
			}
		}
		b, err := c.MineFromMempool(m, st, difficulty)
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		if err := storage.Save(chainFile, c); err != nil {
			fmt.Println("Error:", err)
			return
		}
		if err := saveMempool(m); err != nil {
			fmt.Println("Error:", err)
			return
		}
		fmt.Printf("Mined block #%d with %d txs (difficulty %d, nonce %d)\n", b.Index, len(b.Transactions), b.Difficulty, b.Nonce)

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
				w, password, err := loadWallet()
				if err != nil {
					fmt.Println("Error membuka wallet terenkripsi:", err)
					fmt.Println("Wallet plaintext tidak digunakan otomatis. Jalankan 'docufank wallet migrate-legacy' jika perlu migrasi.")
					return
				}
				defer clearPassword(password)
				defer clearWalletPrivateKeys(w)
				// pakai akun pertama
				if len(w.Accounts) == 0 {
					fmt.Println("Error: wallet tidak memiliki akun.")
					return
				}
				acc := w.Accounts[0]
				b, err := c.AddSigned(h, acc.Private, difficulty)
				acc.Private = ""
				if err != nil {
					fmt.Println("Error:", err)
					return
				}
				if err := storage.Save(chainFile, c); err != nil {
					fmt.Println("Error:", err)
					return
				}
				fmt.Printf("Recorded doc hash %s at block #%d (difficulty %d, nonce %d)\n", h, b.Index, b.Difficulty, b.Nonce)
				fmt.Printf("Signed by %s (%s)\n", b.Signer, acc.Address)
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

func handleWallet(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: docufank wallet <new|list|import|show|scan|migrate-legacy|verify-encrypted>")
		return
	}

	switch args[0] {
	case "verify-encrypted":
		verifyEncryptedWallet(args[1:])
		return
	case "migrate-legacy", "encrypt":
		encryptLegacyWallet()
		return
	case "export":
		fmt.Println("Error: wallet export ke terminal dinonaktifkan untuk mencegah kebocoran private key.")
		fmt.Println("Simpan backup terenkripsi melalui mekanisme backup offline.")
		return
	case "new", "import":
		handleWalletCreateOrImport(args)
		return
	}

	w, password, err := loadWallet()
	if err != nil {
		fmt.Println("Error membuka wallet terenkripsi:", err)
		fmt.Println("Wallet plaintext tidak digunakan otomatis. Jalankan 'docufank wallet migrate-legacy' jika perlu migrasi.")
		return
	}
	defer clearPassword(password)
	defer clearWalletPrivateKeys(w)

	switch args[0] {
	case "list":
		if len(w.Accounts) == 0 {
			fmt.Println("Wallet has no accounts")
			return
		}
		for _, a := range w.Accounts {
			fmt.Printf("%s label=%q public=%s\n", a.Address, a.Label, a.Public)
		}
	case "show":
		if len(args) < 2 {
			fmt.Println("Usage: docufank wallet show <address>")
			return
		}
		acc, ok := w.ByAddress(args[1])
		if !ok {
			fmt.Println("Address not found")
			return
		}
		fmt.Printf("Address: %s\nLabel: %s\nPublic: %s\n", acc.Address, acc.Label, acc.Public)
	case "scan":
		c, err := storage.Load(chainFile)
		if err != nil {
			fmt.Println("Error loading blockchain:", err)
			fmt.Println("Blockchain data was not changed.")
			return
		}
		result, err := w.Scan(c)
		if err != nil {
			fmt.Println("Wallet scan failed:", err)
			return
		}
		fmt.Println()
		fmt.Println("DOCUFANK WALLET SCAN")
		fmt.Println("==============================")
		for _, account := range result.Accounts {
			fmt.Printf("\nLabel       : %s\n", account.Label)
			fmt.Printf("Address     : %s\n", account.Address)
			fmt.Printf("Balance     : %d DOCU\n", account.Balance)
			fmt.Printf("Nonce       : %d\n", account.Nonce)
			fmt.Printf("Transactions: %d\n", len(account.Transactions))
			for _, record := range account.Transactions {
				fmt.Printf("  Block #%d | %s | %d DOCU | %s -> %s\n",
					record.BlockHeight, record.Direction, record.Transaction.Amount,
					record.Transaction.From, record.Transaction.To)
			}
		}
		fmt.Println("\n==============================")
		fmt.Printf("Total Balance : %d DOCU\n", result.TotalBalance)
		fmt.Printf("Block Height  : %d\n", result.BlockHeight)
		fmt.Println("Scan completed successfully.")
	default:
		fmt.Println("Unknown wallet command")
		fmt.Println("Available: new, list, import, show, scan, migrate-legacy, verify-encrypted")
	}
}
