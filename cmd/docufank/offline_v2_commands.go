package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/p2p_utxo"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/wallet"
	"golang.org/x/term"
)

func buildOfflineSigningRequest(
	db *storage.DatabaseV2,
	fromAddress, toAddress string,
	amount, fee int64,
	now time.Time,
) (utxo.OfflineSigningRequest, utxo.OfflineSigningAmounts, error) {
	var request utxo.OfflineSigningRequest
	var amounts utxo.OfflineSigningAmounts
	if db == nil || len(db.Blocks) == 0 {
		return request, amounts, errors.New("verified V2 database is required")
	}
	if !wallet.IsValidAddress(fromAddress) || !wallet.IsValidAddress(toAddress) {
		return request, amounts, errors.New("sender or recipient address is invalid")
	}
	if amount <= 0 || fee < 0 || amount > int64(^uint64(0)>>1)-fee {
		return request, amounts, errors.New("amount or fee is outside allowed limits")
	}
	target := amount + fee
	available := make([]storage.UTXOEntryV2, 0)
	for _, entry := range db.UTXOs {
		if entry.Output.Address == fromAddress {
			available = append(available, entry)
		}
	}
	sort.Slice(available, func(i, j int) bool {
		if available[i].OutPoint.TxID != available[j].OutPoint.TxID {
			return available[i].OutPoint.TxID < available[j].OutPoint.TxID
		}
		return available[i].OutPoint.Index < available[j].OutPoint.Index
	})
	var selected []storage.UTXOEntryV2
	for _, entry := range available {
		if entry.Output.Value <= 0 || entry.Output.Value > int64(^uint64(0)>>1)-amounts.InputTotal {
			return request, utxo.OfflineSigningAmounts{}, errors.New("available input total overflow or invalid UTXO")
		}
		selected = append(selected, entry)
		amounts.InputTotal += entry.Output.Value
		if amounts.InputTotal >= target {
			break
		}
	}
	if amounts.InputTotal < target {
		return request, utxo.OfflineSigningAmounts{}, errors.New("insufficient confirmed DOCU balance for amount and fee")
	}
	tx := utxo.Transaction{Version: 1}
	for _, entry := range selected {
		tx.Inputs = append(tx.Inputs, utxo.TxInput{PreviousOutPoint: entry.OutPoint})
		request.Previous = append(request.Previous, utxo.PreviousOutputClaim{
			OutPoint: entry.OutPoint,
			Value:    entry.Output.Value,
			Address:  entry.Output.Address,
		})
	}
	tx.Outputs = append(tx.Outputs, utxo.TxOutput{Value: amount, Address: toAddress})
	change := amounts.InputTotal - target
	if change > 0 {
		tx.Outputs = append(tx.Outputs, utxo.TxOutput{Value: change, Address: fromAddress})
	}
	amounts.OutputTotal = amount + change
	amounts.Fee = fee
	tip := db.Blocks[len(db.Blocks)-1]
	expires := now.Add(30 * time.Minute).UTC()
	request.FormatVersion = utxo.OfflineSigningFormatVersion
	request.NetworkID = utxo.OfflineSigningNetworkID
	request.CreatedAt = now.UTC()
	request.ExpiresAt = &expires
	request.ChainHeight = tip.Height
	request.ChainTip = tip.Hash
	request.Transaction = tx
	if err := request.ValidateStructure(now); err != nil {
		return utxo.OfflineSigningRequest{}, utxo.OfflineSigningAmounts{}, err
	}
	return request, amounts, nil
}

// runV2CreateOfflinePackage builds a data-only unsigned request and a matching
// independently verifiable snapshot from one verified database read.
func runV2CreateOfflinePackage(args []string) {
	if len(args) < 6 || len(args) > 7 {
		fmt.Println("Usage: docufank create-offline-package-v2 <from-address> <to-address> <amount-duf> <fee-duf> <request-file> <snapshot-file> [database-path]")
		return
	}
	amount, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil {
		fmt.Println("Amount duf tidak valid:", err)
		return
	}
	fee, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil {
		fmt.Println("Fee duf tidak valid:", err)
		return
	}
	databasePath := chainV2File
	if len(args) == 7 && args[6] != "" {
		databasePath = args[6]
	}
	requestPath, err := filepath.Abs(args[4])
	if err != nil {
		fmt.Println("Request path tidak valid:", err)
		return
	}
	snapshotPath, err := filepath.Abs(args[5])
	if err != nil {
		fmt.Println("Snapshot path tidak valid:", err)
		return
	}
	if requestPath == snapshotPath {
		fmt.Println("Request dan snapshot harus menggunakan dua file berbeda.")
		return
	}
	db, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Database V2 tidak lolos verifikasi:", err)
		return
	}
	now := time.Now().UTC()
	request, amounts, err := buildOfflineSigningRequest(db, args[0], args[1], amount, fee, now)
	if err != nil {
		fmt.Println("Pembuatan request ditolak:", err)
		return
	}
	requestBytes, err := json.MarshalIndent(request, "", "  ")
	if err != nil {
		fmt.Println("Encode request gagal:", err)
		return
	}
	snapshotBytes, err := storage.EncodeOfflineSnapshotV2(db, now)
	if err != nil {
		fmt.Println("Encode snapshot gagal:", err)
		return
	}
	if err := writeNewPrivateFile(snapshotPath, snapshotBytes); err != nil {
		fmt.Println("Penyimpanan snapshot gagal:", err)
		return
	}
	if err := writeNewPrivateFile(requestPath, requestBytes); err != nil {
		_ = os.Remove(snapshotPath)
		fmt.Println("Penyimpanan request gagal; snapshot sementara dibersihkan:", err)
		return
	}
	digest, _ := request.Digest()
	tip := db.Blocks[len(db.Blocks)-1]
	fmt.Println("DOCUFANK V2 OFFLINE SIGNING PACKAGE CREATED")
	fmt.Println("Network       :", storage.OfflineSnapshotV2NetworkID)
	fmt.Println("Checkpoint    :", tip.Height)
	fmt.Println("Block hash    :", tip.Hash)
	fmt.Println("Request file  :", requestPath)
	fmt.Println("Snapshot file :", snapshotPath)
	fmt.Println("Input total   :", formatDUF(amounts.InputTotal))
	fmt.Println("Recipient     :", args[1])
	fmt.Println("Amount        :", formatDUF(amount))
	fmt.Println("Change        :", formatDUF(amounts.InputTotal-amount-fee))
	fmt.Println("Fee           :", formatDUF(fee))
	fmt.Println("Request digest:", digest)
	fmt.Println("Pindahkan hanya request dan snapshot ke perangkat offline; jangan pindahkan wallet terenkripsi.")
}

func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("file path is empty")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular non-symlink file", path)
	}
	if info.Size() <= 0 || info.Size() > maxBytes {
		return nil, fmt.Errorf("%s size is outside allowed limits", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%s exceeds size limit", path)
	}
	return data, nil
}

func writeNewPrivateFile(path string, data []byte) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("output path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create new output file without overwrite: %w", err)
	}
	ok := false
	defer func() {
		_ = file.Close()
		if !ok {
			_ = os.Remove(path)
		}
	}()
	if err := file.Chmod(0600); err != nil {
		return fmt.Errorf("protect output file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write output file: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync output file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close output file: %w", err)
	}
	ok = true
	return nil
}

func formatDUF(value int64) string {
	return fmt.Sprintf("%d.%08d DOCU", value/100000000, value%100000000)
}

// runV2OfflineSign runs only on the offline signing device. The wallet is
// unlocked after the transaction details have been displayed and approved.
func runV2OfflineSign(args []string) {
	if len(args) != 5 {
		fmt.Println("Usage: docufank offline-sign-v2 <request-file> <snapshot-file> <trusted-height> <trusted-block-hash> <signed-output-file>")
		return
	}
	now := time.Now().UTC()
	height, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil {
		fmt.Println("Trusted height tidak valid:", err)
		return
	}
	anchor := storage.SnapshotAnchorV2{
		NetworkID: storage.OfflineSnapshotV2NetworkID,
		Height:    height,
		BlockHash: strings.ToLower(strings.TrimSpace(args[3])),
	}
	db, err := storage.LoadAndVerifyOfflineSnapshotV2(
		args[1], anchor, storage.ConsensusDifficultyRuleV2, now,
	)
	if err != nil {
		fmt.Println("SNAPSHOT DITOLAK:", err)
		return
	}
	requestBytes, err := readBoundedRegularFile(args[0], utxo.MaxOfflineSigningRequest)
	if err != nil {
		fmt.Println("REQUEST DITOLAK:", err)
		return
	}
	request, err := utxo.DecodeOfflineSigningRequest(requestBytes, now)
	if err != nil {
		fmt.Println("REQUEST DITOLAK:", err)
		return
	}
	tip := db.Blocks[len(db.Blocks)-1]
	if request.ChainHeight != tip.Height || request.ChainTip != tip.Hash {
		fmt.Println("REQUEST DITOLAK: request checkpoint tidak sama persis dengan snapshot terverifikasi.")
		return
	}
	state, err := db.RestoreConsensusState()
	if err != nil {
		fmt.Println("Gagal membangun UTXO dari snapshot:", err)
		return
	}
	amounts, err := utxo.ValidateOfflineSigningRequestAgainstUTXO(request, state.UTXO, now)
	if err != nil {
		fmt.Println("REQUEST DITOLAK:", err)
		return
	}
	digest, err := request.Digest()
	if err != nil {
		fmt.Println("Gagal menghitung digest request:", err)
		return
	}

	fmt.Println()
	fmt.Println("DOCUFANK V2 OFFLINE FOUNDER SIGNER")
	fmt.Println("========================================")
	fmt.Println("Network       :", storage.OfflineSnapshotV2NetworkID)
	fmt.Println("Checkpoint    :", tip.Height)
	fmt.Println("Block hash    :", tip.Hash)
	fmt.Println("Request digest:", digest)
	fmt.Println("INPUTS")
	for i, claim := range request.Previous {
		fmt.Printf("  %d. %s | %s | %d duf\n", i+1, claim.Address, claim.OutPoint.TxID, claim.Value)
	}
	fmt.Println("OUTPUTS")
	owned := make(map[string]bool)
	for _, claim := range request.Previous {
		owned[claim.Address] = true
	}
	for i, output := range request.Transaction.Outputs {
		kind := "recipient"
		if owned[output.Address] {
			kind = "possible change (verify manually)"
		}
		fmt.Printf("  %d. %s | %s | %s\n", i+1, output.Address, formatDUF(output.Value), kind)
	}
	fmt.Println("Input total   :", formatDUF(amounts.InputTotal))
	fmt.Println("Output total  :", formatDUF(amounts.OutputTotal))
	fmt.Println("Network fee   :", formatDUF(amounts.Fee))
	fmt.Println()
	fmt.Println("PERIKSA SENDIRI SEMUA ALAMAT, NILAI, CHANGE, DAN FEE.")
	fmt.Println("Jika ada satu detail tidak dikenal, batalkan proses.")
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Println("Penandatanganan ditolak: persetujuan harus melalui terminal interaktif.")
		return
	}
	fmt.Print("Ketik SIGN untuk menyetujui transaksi ini: ")
	approval, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(approval) != "SIGN" {
		fmt.Println("Dibatalkan. Tidak ada tanda tangan dibuat.")
		return
	}

	w, password, err := loadWallet()
	if err != nil {
		fmt.Println("Gagal membuka encrypted wallet offline:", err)
		return
	}
	defer clearPassword(password)
	defer clearWalletPrivateKeys(w)

	signed, _, err := utxo.SignOfflineSigningRequest(request, state.UTXO, w, time.Now().UTC())
	if err != nil {
		fmt.Println("PENANDATANGANAN DITOLAK:", err)
		return
	}
	encoded, err := json.MarshalIndent(signed, "", "  ")
	if err != nil {
		fmt.Println("Gagal encode signed transaction:", err)
		return
	}
	if err := writeNewPrivateFile(args[4], encoded); err != nil {
		fmt.Println("Gagal menyimpan signed transaction:", err)
		return
	}
	txID, err := signed.Transaction.ID()
	if err != nil {
		fmt.Println("Signed transaction tersimpan, tetapi ID gagal dihitung:", err)
		return
	}
	fmt.Println()
	fmt.Println("SIGNED TRANSACTION CREATED")
	fmt.Println("Transaction ID:", txID)
	fmt.Println("Output file   :", args[4])
	fmt.Println("Wallet/private key tidak disertakan dalam file.")
}

// runV2ImportSigned validates a signed response against the current local
// canonical chain, then relays it to ready V2 peers. It never unlocks a wallet.
func runV2ImportSigned(args []string) {
	args, transport, parseErr := parseV2TransportOptions(args)
	if parseErr != nil {
		fmt.Println("Opsi transport tidak valid:", parseErr)
		return
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Println("Usage: docufank import-signed-v2 <request-file> <signed-file> <peer-host:port[,peer...]> [database-path] [--tls-cert FILE --tls-key FILE --tls-ca FILE]")
		return
	}
	now := time.Now().UTC()
	requestBytes, err := readBoundedRegularFile(args[0], utxo.MaxOfflineSigningRequest)
	if err != nil {
		fmt.Println("Request ditolak:", err)
		return
	}
	request, err := utxo.DecodeOfflineSigningRequest(requestBytes, now)
	if err != nil {
		fmt.Println("Request ditolak:", err)
		return
	}
	signedBytes, err := readBoundedRegularFile(args[1], utxo.MaxOfflineSignedTransaction)
	if err != nil {
		fmt.Println("Signed response ditolak:", err)
		return
	}
	databasePath := chainV2File
	if len(args) == 4 && strings.TrimSpace(args[3]) != "" {
		databasePath = args[3]
	}
	db, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Database V2 tidak lolos verifikasi:", err)
		return
	}
	if request.ChainHeight >= uint64(len(db.Blocks)) || db.Blocks[request.ChainHeight].Hash != request.ChainTip {
		fmt.Println("Request ditolak: checkpoint request bukan bagian dari chain lokal yang aktif.")
		return
	}
	currentState, err := storage.ReplayV2(db, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal replay UTXO chain:", err)
		return
	}
	signed, err := utxo.DecodeOfflineSignedTransaction(signedBytes, request, currentState.UTXO, now)
	if err != nil {
		fmt.Println("SIGNED TRANSACTION DITOLAK:", err)
		return
	}
	txID, err := signed.Transaction.ID()
	if err != nil {
		fmt.Println("Gagal menghitung transaction ID:", err)
		return
	}

	node, err := p2p_utxo.NewNode(db, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		fmt.Println("Gagal membuat relay node:", err)
		return
	}
	defer node.Close()
	if err := configureV2Transport(node, transport); err != nil {
		fmt.Println("Konfigurasi transport gagal:", err)
		return
	}
	if err := node.Listen("127.0.0.1:0"); err != nil {
		fmt.Println("Gagal membuka listener lokal:", err)
		return
	}
	peerAddresses := strings.Split(args[2], ",")
	for _, peerAddress := range peerAddresses {
		peerAddress = strings.TrimSpace(peerAddress)
		if peerAddress == "" {
			continue
		}
		if err := node.AddSeed(peerAddress); err != nil {
			fmt.Println("Peer ditolak:", peerAddress, err)
			return
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	for node.Peers() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if node.Peers() == 0 {
		fmt.Println("IMPORT DIBATALKAN: tidak ada peer DOCUFANK V2 yang terhubung dan siap.")
		return
	}
	if err := node.BroadcastTransaction(signed.Transaction); err != nil {
		fmt.Println("Mempool admission/relay gagal:", err)
		return
	}
	fmt.Println("DOCUFANK V2 SIGNED TRANSACTION RELAYED")
	fmt.Println("Transaction ID :", txID)
	fmt.Println("Ready peers    :", node.Peers())
	fmt.Println("Network        :", p2p_utxo.NetworkID)
	fmt.Println("Wallet unlock  : tidak dilakukan")
	fmt.Println("Catatan        : relay terkirim ke peer siap; protokol saat ini belum memberikan ACK penerimaan mempool dari peer.")
	time.Sleep(750 * time.Millisecond)
}
