package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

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

func loadWallet() (*wallet.Wallet, error) {
	if _, err := os.Stat(encryptedWalletFile); err == nil {
		password, err := readPassword("Password wallet: ")
		if err != nil {
			return nil, err
		}
		defer clearPassword(password)
		return wallet.LoadEncrypted(encryptedWalletFile, password)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect encrypted wallet: %w", err)
	}
	if _, err := os.Stat(walletFile); err == nil {
		return nil, fmt.Errorf("wallet plaintext terdeteksi; jalankan 'docufank wallet encrypt' sebelum signing")
	}
	return nil, fmt.Errorf("encrypted wallet not found")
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
		fmt.Println("Usage: docufank <wallet|add|verify|list|balance|state|tx|mempool|mine|fund> [args]")
		return
	}

	switch os.Args[1] {
	case "init-v2":
		runV2Init()

	case "balance-v2":
		runV2Balance(os.Args[2:])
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
		w, err := loadWallet()
		if err != nil {
			fmt.Println("Error: wallet not found. Run 'docufank wallet new' first.")
			return
		}
		acc, ok := w.ByAddress(fromAddr)
		if !ok {
			fmt.Println("Error: from address not in wallet")
			return
		}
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
				w, err := loadWallet()
				if err != nil {
					fmt.Println("Error: wallet not found. Run 'docufank wallet new' first.")
					return
				}
				// pakai akun pertama
				acc := w.Accounts[0]
				b, err := c.AddSigned(h, acc.Private, difficulty)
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
	if len(args) < 1 {
		fmt.Println("Usage: docufank wallet <new|list|import|export|show|scan|encrypt> [args]")
		return
	}
	if args[0] == "encrypt" {
		encryptLegacyWallet()
		return
	}

	var w *wallet.Wallet
	var password []byte
	var err error
	if args[0] == "new" {
		if _, statErr := os.Stat(encryptedWalletFile); statErr == nil {
			password, err = readPassword("Password wallet: ")
			if err == nil {
				w, err = wallet.LoadEncrypted(encryptedWalletFile, password)
			}
		} else if !os.IsNotExist(statErr) {
			err = statErr
		} else if _, legacyErr := os.Stat(walletFile); legacyErr == nil {
			err = fmt.Errorf("wallet plaintext ditemukan; jalankan 'docufank wallet encrypt' terlebih dahulu")
		} else {
			w = wallet.New()
			password, err = promptNewPassword()
		}
	} else {
		password, err = readPassword("Password wallet: ")
		if err == nil {
			w, err = wallet.LoadEncrypted(encryptedWalletFile, password)
		}
	}
	if err != nil {
		clearPassword(password)
		fmt.Println("Error:", err)
		return
	}
	defer clearPassword(password)

	save := func() error {
		if _, statErr := os.Stat(encryptedWalletFile); os.IsNotExist(statErr) {
			return wallet.SaveEncrypted(encryptedWalletFile, w, password)
		}
		return wallet.SaveEncryptedReplace(encryptedWalletFile, w, password)
	}

	switch args[0] {
	case "new":
		label := ""
		if len(args) > 1 {
			label = args[1]
		}
		acc, createErr := w.NewAccount(label)
		if createErr != nil {
			fmt.Println("Error:", createErr)
			return
		}
		if saveErr := save(); saveErr != nil {
			fmt.Println("Error saving encrypted wallet:", saveErr)
			return
		}
		fmt.Printf("Address: %s\nPublic:  %s\n", acc.Address, acc.Public)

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

	case "import":
		if len(args) < 2 {
			fmt.Println("Usage: docufank wallet import <label> (private key diminta secara tersembunyi)")
			return
		}
		privateKey, readErr := readPassword("Private key hex: ")
		if readErr != nil {
			fmt.Println("Error:", readErr)
			return
		}
		acc, importErr := w.Import(args[1], strings.TrimSpace(string(privateKey)))
		clearPassword(privateKey)
		if importErr != nil {
			fmt.Println("Error:", importErr)
			return
		}
		if saveErr := save(); saveErr != nil {
			fmt.Println("Error saving encrypted wallet:", saveErr)
			return
		}
		fmt.Printf("Imported: %s\n", acc.Address)

	case "export":
		includePrivate := len(args) > 1 && args[1] == "--private"
		fmt.Println("WARNING: exported wallet data is sensitive; keep it offline.")
		exportWallet := *w
		exportWallet.Accounts = append([]wallet.Account(nil), w.Accounts...)
		if !includePrivate {
			for i := range exportWallet.Accounts {
				exportWallet.Accounts[i].Private = ""
			}
			fmt.Println("Private keys omitted. Use 'wallet export --private' only when absolutely necessary.")
		}
		data, marshalErr := json.MarshalIndent(exportWallet, "", "  ")
		if marshalErr != nil {
			fmt.Println("Error:", marshalErr)
			return
		}
		fmt.Println(string(data))

	case "scan":
		c, loadErr := storage.Load(chainFile)
		if loadErr != nil {
			fmt.Println("Error loading blockchain:", loadErr)
			return
		}
		result, scanErr := w.Scan(c)
		if scanErr != nil {
			fmt.Println("Wallet scan failed:", scanErr)
			return
		}
		for _, account := range result.Accounts {
			fmt.Printf("%s | %s | balance=%d DOCU | nonce=%d | txs=%d\n",
				account.Label, account.Address, account.Balance, account.Nonce, len(account.Transactions))
		}
		fmt.Printf("Total balance: %d DOCU | block height: %d\n", result.TotalBalance, result.BlockHeight)

	default:
		fmt.Println("Unknown wallet command")
		fmt.Println("Available: new, list, show, import, export, scan, encrypt")
	}
}
