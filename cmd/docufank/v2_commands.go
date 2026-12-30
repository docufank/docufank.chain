package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/docufank/docufank.chain/internal/p2p_utxo"
	"github.com/docufank/docufank.chain/internal/storage"
)

const chainV2File = "chain-v2.json"

const founderV2Address = "df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f"

type v2TransportOptions struct {
	certFile      string
	keyFile       string
	caFile        string
	allowlistFile string
	revokedFile   string
	peerStoreFile string
	dnsSeeds      []string
}

// parseV2TransportOptions removes optional TLS flags while preserving the
// established positional command syntax.
func parseV2TransportOptions(args []string) ([]string, v2TransportOptions, error) {
	var positional []string
	var options v2TransportOptions
	seen := make(map[string]struct{})
	for i := 0; i < len(args); i++ {
		option := args[i]
		if option != "--tls-cert" && option != "--tls-key" && option != "--tls-ca" && option != "--tls-allowlist" && option != "--tls-revoked" && option != "--peer-store" && option != "--dns-seed" {
			if strings.HasPrefix(option, "--tls-") {
				return nil, options, fmt.Errorf("unknown TLS option: %s", option)
			}
			positional = append(positional, option)
			continue
		}
		if _, exists := seen[option]; exists && option != "--dns-seed" {
			return nil, options, fmt.Errorf("duplicate TLS option: %s", option)
		}
		if option != "--dns-seed" {
			seen[option] = struct{}{}
		}
		if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
			return nil, options, fmt.Errorf("%s requires a value", option)
		}
		i++
		switch option {
		case "--tls-cert":
			options.certFile = args[i]
		case "--tls-key":
			options.keyFile = args[i]
		case "--tls-ca":
			options.caFile = args[i]
		case "--tls-allowlist":
			options.allowlistFile = args[i]
		case "--tls-revoked":
			options.revokedFile = args[i]
		case "--peer-store":
			options.peerStoreFile = args[i]
		case "--dns-seed":
			options.dnsSeeds = append(options.dnsSeeds, args[i])
		}
	}
	count := 0
	for _, value := range []string{options.certFile, options.keyFile, options.caFile} {
		if value != "" {
			count++
		}
	}
	if count != 0 && count != 3 {
		return nil, options, errors.New("TLS requires --tls-cert, --tls-key, and --tls-ca together")
	}
	if (options.allowlistFile != "" || options.revokedFile != "") && options.certFile == "" {
		return nil, options, errors.New("peer certificate policy requires mutual TLS flags")
	}
	if options.revokedFile != "" && options.allowlistFile == "" {
		return nil, options, errors.New("--tls-revoked requires --tls-allowlist")
	}
	return positional, options, nil
}

// readV2FingerprintFile reads one SHA-256 certificate fingerprint per line.
// Blank lines and lines beginning with # are ignored.
func readV2FingerprintFile(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open fingerprint file %q: %w", path, err)
	}
	defer file.Close()

	var fingerprints []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024), 4096)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(fingerprints) >= 4096 {
			return nil, fmt.Errorf("fingerprint file %q exceeds 4096 entries", path)
		}
		fingerprints = append(fingerprints, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read fingerprint file %q: %w", path, err)
	}
	return fingerprints, nil
}

// resolveV2DNSSeeds discovers peer endpoints from DNS SRV records. SRV
// targets retain their hostnames so TLS certificate name verification remains
// enabled instead of dialing an unverified IP address.
func resolveV2DNSSeeds(domains []string) ([]string, error) {
	seen := make(map[string]struct{})
	var addresses []string
	for _, domain := range domains {
		domain = strings.TrimSuffix(strings.TrimSpace(domain), ".")
		if domain == "" || strings.ContainsAny(domain, " /\\\\") {
			return nil, fmt.Errorf("invalid DNS seed domain %q", domain)
		}
		_, records, err := net.LookupSRV("docufank", "tcp", domain)
		if err != nil {
			return nil, fmt.Errorf("resolve DNS seed %q: %w", domain, err)
		}
		for _, record := range records {
			target := strings.TrimSuffix(record.Target, ".")
			address := net.JoinHostPort(target, fmt.Sprint(record.Port))
			if _, ok := seen[address]; !ok {
				seen[address] = struct{}{}
				addresses = append(addresses, address)
			}
			if len(addresses) > 128 {
				return nil, errors.New("DNS seed result exceeds 128 peers")
			}
		}
	}
	return addresses, nil
}

func loadV2BootstrapPeers(node *p2p_utxo.Node, options v2TransportOptions) error {
	if options.peerStoreFile != "" {
		if err := node.LoadPeerStore(options.peerStoreFile); err != nil {
			return err
		}
	}
	dnsPeers, err := resolveV2DNSSeeds(options.dnsSeeds)
	if err != nil {
		return err
	}
	for _, address := range dnsPeers {
		if err := node.AddSeed(address); err != nil {
			return err
		}
	}
	return nil
}

func configureV2Transport(node *p2p_utxo.Node, options v2TransportOptions) error {
	if options.certFile == "" {
		if options.allowlistFile != "" || options.revokedFile != "" {
			return errors.New("peer certificate policy requires mutual TLS")
		}
		return nil
	}
	if err := node.EnableMutualTLS(options.certFile, options.keyFile, options.caFile); err != nil {
		return err
	}
	if options.allowlistFile == "" && options.revokedFile == "" {
		return nil
	}
	allowed, err := readV2FingerprintFile(options.allowlistFile)
	if err != nil {
		return err
	}
	revoked, err := readV2FingerprintFile(options.revokedFile)
	if err != nil {
		return err
	}
	if err := node.SetPeerCertificatePolicy(allowed, revoked); err != nil {
		return fmt.Errorf("configure peer certificate policy: %w", err)
	}
	return nil
}

// runV2Init membuat database V2 baru dari Genesis.
// Database yang sudah ada tidak akan ditimpa.
func runV2Init(args []string) {
	databasePath := chainV2File
	if len(args) > 0 && args[0] != "" {
		databasePath = args[0]
	}
	db, err := storage.InitializeV2(databasePath)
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
	fmt.Println("Database       :", databasePath)
	fmt.Println("Genesis hash   :", db.GenesisHash)
	fmt.Println("Founder address:", founderV2Address)
	fmt.Println("Total issued   :", db.TotalIssued, "duf")
	fmt.Println("Mining issued  :", db.TotalMiningIssued, "duf")
	fmt.Println("UTXO count     :", len(db.UTXOs))
	fmt.Println()
	fmt.Println("Periksa saldo dengan:")
	fmt.Println("go run ./cmd/docufank balance-v2", founderV2Address, "(default database)")
}

// runV2Balance membaca saldo dari UTXO database V2.
// runV2ExportSnapshotV2 exports the fully replay-verified local V2 chain
// into a portable file for transfer to an offline signing device.
func runV2ExportSnapshotV2(args []string) {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Println("Usage: docufank export-snapshot-v2 <output-file> [database-path]")
		return
	}
	databasePath := chainV2File
	if len(args) > 1 && args[1] != "" {
		databasePath = args[1]
	}
	db, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal memverifikasi blockchain V2 sebelum ekspor:", err)
		return
	}
	outputPath := args[0]
	if err := storage.SaveOfflineSnapshotV2(outputPath, db, time.Now().UTC()); err != nil {
		fmt.Println("Ekspor snapshot offline gagal:", err)
		return
	}
	tip := db.Blocks[len(db.Blocks)-1]
	fmt.Println("DOCUFANK V2 OFFLINE SNAPSHOT EXPORTED")
	fmt.Println("File         :", outputPath)
	fmt.Println("Network      :", storage.OfflineSnapshotV2NetworkID)
	fmt.Println("Height       :", tip.Height)
	fmt.Println("Trusted tip  :", tip.Hash)
	fmt.Println("Genesis      :", db.GenesisHash)
	fmt.Println("UTXO entries :", len(db.UTXOs))
	fmt.Println("Catat height dan trusted tip melalui kanal tepercaya yang TERPISAH dari file snapshot.")
	fmt.Println("Snapshot ini belum dipercaya oleh signer sampai anchor independen cocok.")
}

// runV2VerifySnapshotV2 verifies a transferred snapshot without network access.
// The expected height/hash must be provisioned independently, not read from
// the snapshot or copied from the same untrusted removable medium.
func runV2VerifySnapshotV2(args []string) {
	if len(args) != 3 || strings.TrimSpace(args[0]) == "" {
		fmt.Println("Usage: docufank verify-snapshot-v2 <snapshot-file> <trusted-height> <trusted-block-hash>")
		return
	}
	height, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		fmt.Println("Trusted height tidak valid:", err)
		return
	}
	anchor := storage.SnapshotAnchorV2{
		NetworkID: storage.OfflineSnapshotV2NetworkID,
		Height:    height,
		BlockHash: strings.ToLower(strings.TrimSpace(args[2])),
	}
	db, err := storage.LoadAndVerifyOfflineSnapshotV2(
		args[0], anchor, storage.ConsensusDifficultyRuleV2, time.Now().UTC(),
	)
	if err != nil {
		fmt.Println("SNAPSHOT DITOLAK:", err)
		return
	}
	tip := db.Blocks[len(db.Blocks)-1]
	fmt.Println("DOCUFANK V2 OFFLINE SNAPSHOT VERIFIED")
	fmt.Println("Network      :", storage.OfflineSnapshotV2NetworkID)
	fmt.Println("Height       :", tip.Height)
	fmt.Println("Block hash   :", tip.Hash)
	fmt.Println("Genesis      :", db.GenesisHash)
	fmt.Println("UTXO entries :", len(db.UTXOs))
	fmt.Println("Total issued :", db.TotalIssued, "duf")
	fmt.Println("Mining issued:", db.TotalMiningIssued, "duf")
	fmt.Println("Status       : VALID against independent anchor and full Genesis replay")
	fmt.Println("Catatan      : offline snapshot tidak menjamin chain paling baru; anchor menentukan checkpoint tepercaya.")
}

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

// runV2Mine starts a short-lived P2P node, mines one V2 block to the
// explicitly supplied payout address, and broadcasts it to ready peers.
func runV2Mine(args []string) {
	args, transport, parseErr := parseV2TransportOptions(args)
	if parseErr != nil {
		fmt.Println("Opsi transport tidak valid:", parseErr)
		return
	}
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Println("Usage: docufank mine-v2 <miner-address> [database-path] [listen-address] [seed-host:port,...] [--tls-cert FILE --tls-key FILE --tls-ca FILE] [--tls-allowlist FILE] [--tls-revoked FILE]")
		return
	}
	minerAddress := strings.TrimSpace(args[0])
	databasePath := chainV2File
	listenAddress := "127.0.0.1:18334"
	if len(args) > 1 && args[1] != "" {
		databasePath = args[1]
	}
	if len(args) > 2 && args[2] != "" {
		listenAddress = args[2]
	}

	db, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal memuat blockchain V2 terverifikasi:", err)
		return
	}
	node, err := p2p_utxo.NewNode(db, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal membuat node mining V2:", err)
		return
	}
	defer node.Close()
	if err := configureV2Transport(node, transport); err != nil {
		fmt.Println("Konfigurasi mutual TLS gagal:", err)
		return
	}
	if err := node.Listen(listenAddress); err != nil {
		fmt.Println("Gagal membuka listener P2P V2:", err)
		return
	}
	if err := loadV2BootstrapPeers(node, transport); err != nil {
		fmt.Println("Bootstrap peer gagal dimuat:", err)
		return
	}
	if len(args) > 3 && strings.TrimSpace(args[3]) != "" {
		for _, seed := range strings.Split(args[3], ",") {
			seed = strings.TrimSpace(seed)
			if seed == "" {
				continue
			}
			if err := node.AddSeed(seed); err != nil {
				fmt.Println("Seed peer ditolak:", seed, err)
				return
			}
		}
		deadline := time.Now().Add(15 * time.Second)
		for node.Peers() == 0 && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
	}
	block, err := node.MineOnce(minerAddress)
	if err != nil {
		fmt.Println("Mining V2 gagal:", err)
		return
	}
	fmt.Println("Blok V2 berhasil ditambang dan disimpan.")
	fmt.Println("Height       :", block.Height)
	fmt.Println("Block hash   :", block.Hash)
	fmt.Println("Miner payout :", minerAddress)
	fmt.Println("Difficulty   :", block.Difficulty)
	fmt.Println("Peers ready  :", node.Peers())
	fmt.Println("Database     :", databasePath)
	if transport.peerStoreFile != "" {
		if err := node.SavePeerStore(transport.peerStoreFile); err != nil {
			fmt.Println("Gagal menyimpan peer store:", err)
		}
	}
	if node.Peers() == 0 {
		fmt.Println("PERINGATAN: blok tersimpan lokal; belum ada peer siap untuk menerima relay.")
	}
	time.Sleep(500 * time.Millisecond)
}

func v2CommandExists() bool {
	_, err := os.Stat(chainV2File)
	return err == nil
}

// runV2Node starts the Genesis-bound UTXO V2 P2P node. It refuses to start
// unless the complete local chain has passed consensus replay verification.
func runV2Node(args []string) {
	args, transport, parseErr := parseV2TransportOptions(args)
	if parseErr != nil {
		fmt.Println("Opsi transport tidak valid:", parseErr)
		return
	}
	listenAddress := "127.0.0.1:18334"
	if len(args) > 0 && args[0] != "" {
		listenAddress = args[0]
	}
	databasePath := chainV2File
	if len(args) > 2 && args[2] != "" {
		databasePath = args[2]
	}

	db, _, err := storage.LoadV2Verified(
		databasePath,
		storage.ConsensusDifficultyRuleV2,
	)
	if err != nil {
		fmt.Println("Gagal memuat blockchain V2 terverifikasi:", err)
		fmt.Println("Inisialisasi database terlebih dahulu dengan: docufank init-v2")
		return
	}

	node, err := p2p_utxo.NewNode(db, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal membuat node P2P V2:", err)
		return
	}
	defer node.Close()

	if err := configureV2Transport(node, transport); err != nil {
		fmt.Println("Konfigurasi mutual TLS gagal:", err)
		return
	}
	if err := node.Listen(listenAddress); err != nil {
		fmt.Println("Gagal membuka listener P2P V2:", err)
		return
	}
	if err := loadV2BootstrapPeers(node, transport); err != nil {
		fmt.Println("Bootstrap peer gagal dimuat:", err)
		return
	}

	if len(args) > 1 && strings.TrimSpace(args[1]) != "" {
		for _, seed := range strings.Split(args[1], ",") {
			seed = strings.TrimSpace(seed)
			if seed == "" {
				continue
			}
			if err := node.AddSeed(seed); err != nil {
				fmt.Println("Seed peer ditolak:", seed, err)
				return
			}
		}
	}

	fmt.Println("docufank UTXO V2 P2P node aktif.")
	fmt.Println("Listen address :", listenAddress)
	fmt.Println("Database       :", databasePath)
	fmt.Println("Genesis hash   :", db.GenesisHash)
	fmt.Println("Block height   :", node.Height())
	fmt.Println("Known peers    :", node.Peers())
	if transport.peerStoreFile != "" {
		fmt.Println("Peer store     :", transport.peerStoreFile)
	}
	fmt.Println("Tekan Ctrl+C untuk menghentikan node.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	if transport.peerStoreFile != "" {
		if err := node.SavePeerStore(transport.peerStoreFile); err != nil {
			fmt.Println("Gagal menyimpan peer store:", err)
		}
	}
	fmt.Println("Menghentikan node P2P V2...")
}
