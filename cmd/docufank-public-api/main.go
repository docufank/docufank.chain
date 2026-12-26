package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/wallet"
)

const (
	defaultDatabase = "chain-v2.json"
	listenAddress   = "127.0.0.1:8081"
)

type ChainStats struct {
	Project             string `json:"project"`
	Network             string `json:"network"`
	VerificationStatus  string `json:"verification_status"`
	Database            string `json:"database"`
	BlockHeight         uint64 `json:"block_height"`
	BlockCount          uint64 `json:"block_count"`
	TransactionCount    uint64 `json:"transaction_count"`
	UTXOCount           uint64 `json:"utxo_count"`
	TotalIssuedDUF      int64  `json:"total_issued_duf"`
	MiningIssuedDUF     int64  `json:"mining_issued_duf"`
	CirculatingUTXODUF  int64  `json:"circulating_utxo_duf"`
	LastBlockHash       string `json:"last_block_hash"`
	LastBlockTimestamp  int64  `json:"last_block_timestamp"`
	LastBlockDifficulty uint8  `json:"last_block_difficulty"`
	GeneratedAt         string `json:"generated_at"`
}

type ErrorResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

type BlockSummary struct {
	Height       uint64 `json:"height"`
	Hash         string `json:"hash"`
	PreviousHash string `json:"previous_hash"`
	Timestamp    int64  `json:"timestamp"`
	Difficulty   uint8  `json:"difficulty"`
	Nonce        uint64 `json:"nonce"`
	TxCount      int    `json:"transaction_count"`
	MerkleRoot   string `json:"merkle_root"`
}

type TransactionSummary struct {
	TxID     string `json:"txid"`
	Coinbase bool   `json:"coinbase"`
	Inputs   int    `json:"input_count"`
	Outputs  int    `json:"output_count"`
}

type TransactionLocation struct {
	Height      uint64           `json:"block_height"`
	BlockHash   string           `json:"block_hash"`
	Timestamp   int64            `json:"block_timestamp"`
	Index       int              `json:"transaction_index"`
	TxID        string           `json:"txid"`
	Transaction utxo.Transaction `json:"transaction"`
}

type AddressHistoryItem struct {
	Height    uint64 `json:"block_height"`
	BlockHash string `json:"block_hash"`
	Timestamp int64  `json:"timestamp"`
	TxID      string `json:"txid"`
	Direction string `json:"direction"`
	Received  int64  `json:"received_duf"`
	Spent     int64  `json:"spent_duf"`
}

func loadVerifiedDatabase() (*storage.DatabaseV2, error) {
	database := os.Getenv("DOCUFUNK_V2_DB")
	if database == "" {
		database = defaultDatabase
	}
	db, _, err := storage.LoadV2Verified(database, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		return nil, err
	}
	return db, nil
}

func loadVerifiedStats() (*ChainStats, error) {
	database := os.Getenv("DOCUFUNK_V2_DB")
	if database == "" {
		database = defaultDatabase
	}
	db, state, err := storage.LoadV2Verified(database, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		return nil, err
	}

	if len(db.Blocks) == 0 {
		return nil, errors.New("blockchain has no blocks")
	}

	var transactionCount uint64
	for _, block := range db.Blocks {
		transactionCount += uint64(len(block.Transactions))
	}

	var circulating int64
	for _, entry := range db.UTXOs {
		if entry.Output.Value < 0 {
			return nil, errors.New("negative UTXO value")
		}
		if entry.Output.Value > math.MaxInt64-circulating {
			return nil, errors.New("UTXO total overflow")
		}
		circulating += entry.Output.Value
	}

	last := db.Blocks[len(db.Blocks)-1]

	return &ChainStats{
		Project:             "docufank",
		Network:             "docufank V2",
		VerificationStatus:  "verified",
		Database:            database,
		BlockHeight:         last.Height,
		BlockCount:          uint64(len(db.Blocks)),
		TransactionCount:    transactionCount,
		UTXOCount:           uint64(len(db.UTXOs)),
		TotalIssuedDUF:      state.TotalIssued,
		MiningIssuedDUF:     state.TotalMiningIssued,
		CirculatingUTXODUF:  circulating,
		LastBlockHash:       last.Hash,
		LastBlockTimestamp:  last.Timestamp,
		LastBlockDifficulty: last.Difficulty,
		GeneratedAt:         time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func writeJSON(w http.ResponseWriter, status int, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func methodGET(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, ErrorResponse{
				Status: "error",
				Error:  "Only GET requests are supported",
			})
			return
		}
		next(w, r)
	}
}

func statsHandler(w http.ResponseWriter, r *http.Request) {
	stats, err := loadVerifiedStats()
	if err != nil {
		log.Printf("V2 verification failed: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
			Status: "unavailable",
			Error:  "Blockchain verification failed",
		})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func makeBlockSummary(block utxoblock.BlockV2) BlockSummary {
	return BlockSummary{
		Height:       block.Height,
		Hash:         block.Hash,
		PreviousHash: block.PreviousHash,
		Timestamp:    block.Timestamp,
		Difficulty:   block.Difficulty,
		Nonce:        block.Nonce,
		TxCount:      len(block.Transactions),
		MerkleRoot:   block.MerkleRoot,
	}
}

func parsePagination(r *http.Request) (int, int, error) {
	limit := 20
	offset := 0

	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			return 0, 0, fmt.Errorf("limit must be between 1 and 100")
		}
		limit = value
	}

	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return 0, 0, fmt.Errorf("offset must be zero or greater")
		}
		offset = value
	}
	return limit, offset, nil
}

func blocksHandler(w http.ResponseWriter, r *http.Request) {
	db, err := loadVerifiedDatabase()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
			Status: "unavailable",
			Error:  "Blockchain verification failed",
		})
		return
	}

	limit, offset, err := parsePagination(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Status: "error", Error: err.Error()})
		return
	}

	total := len(db.Blocks)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	items := make([]BlockSummary, 0, end-offset)
	for i := end - 1; i >= offset; i-- {
		items = append(items, makeBlockSummary(db.Blocks[i]))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"verification_status": "verified",
		"total":               total,
		"limit":               limit,
		"offset":              offset,
		"blocks":              items,
	})
}

func blockDetailHandler(w http.ResponseWriter, r *http.Request) {
	identifier := strings.TrimPrefix(r.URL.Path, "/v1/chain/blocks/")
	if identifier == "" || strings.Contains(identifier, "/") {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Status: "error", Error: "Invalid block identifier"})
		return
	}

	db, err := loadVerifiedDatabase()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{Status: "unavailable", Error: "Blockchain verification failed"})
		return
	}

	var selected *utxoblock.BlockV2

	if height, parseErr := strconv.ParseUint(identifier, 10, 64); parseErr == nil {
		if height < uint64(len(db.Blocks)) {
			selected = &db.Blocks[height]
		}
	} else {
		for i := range db.Blocks {
			if strings.EqualFold(db.Blocks[i].Hash, identifier) {
				selected = &db.Blocks[i]
				break
			}
		}
	}

	if selected == nil {
		writeJSON(w, http.StatusNotFound, ErrorResponse{Status: "not_found", Error: "Block not found"})
		return
	}

	summaries := make([]TransactionSummary, 0, len(selected.Transactions))
	for _, transaction := range selected.Transactions {
		txid, err := transaction.ID()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Unable to calculate transaction ID"})
			return
		}
		summaries = append(summaries, TransactionSummary{
			TxID:     txid,
			Coinbase: transaction.Coinbase,
			Inputs:   len(transaction.Inputs),
			Outputs:  len(transaction.Outputs),
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"verification_status": "verified",
		"block":               makeBlockSummary(*selected),
		"transactions":        summaries,
		"block_data":          selected,
	})
}

func transactionHandler(w http.ResponseWriter, r *http.Request) {
	txid := strings.TrimPrefix(r.URL.Path, "/v1/chain/transactions/")
	if len(txid) != 64 || strings.Contains(txid, "/") {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Status: "error", Error: "Invalid transaction ID"})
		return
	}

	db, err := loadVerifiedDatabase()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{Status: "unavailable", Error: "Blockchain verification failed"})
		return
	}

	for _, block := range db.Blocks {
		for index, transaction := range block.Transactions {
			id, err := transaction.ID()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Unable to calculate transaction ID"})
				return
			}
			if strings.EqualFold(id, txid) {
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"verification_status": "verified",
					"transaction": TransactionLocation{
						Height:      block.Height,
						BlockHash:   block.Hash,
						Timestamp:   block.Timestamp,
						Index:       index,
						TxID:        id,
						Transaction: transaction,
					},
				})
				return
			}
		}
	}

	writeJSON(w, http.StatusNotFound, ErrorResponse{Status: "not_found", Error: "Transaction not found"})
}

func addressHandler(w http.ResponseWriter, r *http.Request) {
	address := strings.TrimPrefix(r.URL.Path, "/v1/chain/addresses/")
	if address == "" || strings.Contains(address, "/") || !wallet.IsValidAddress(address) {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Status: "error", Error: "Invalid DOCU address"})
		return
	}

	db, err := loadVerifiedDatabase()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{Status: "unavailable", Error: "Blockchain verification failed"})
		return
	}

	knownOutputs := make(map[utxo.OutPoint]utxo.TxOutput)
	history := make([]AddressHistoryItem, 0)
	var totalReceived int64
	var totalSpent int64

	for _, block := range db.Blocks {
		for _, transaction := range block.Transactions {
			txid, err := transaction.ID()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Unable to calculate transaction ID"})
				return
			}

			var received int64
			var spent int64

			for _, input := range transaction.Inputs {
				previous, exists := knownOutputs[input.PreviousOutPoint]
				if exists && previous.Address == address {
					if previous.Value > math.MaxInt64-spent {
						writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Address amount overflow"})
						return
					}
					spent += previous.Value
				}
			}

			for index, output := range transaction.Outputs {
				if output.Address == address {
					if output.Value > math.MaxInt64-received {
						writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Address amount overflow"})
						return
					}
					received += output.Value
				}

				knownOutputs[utxo.OutPoint{TxID: txid, Index: uint32(index)}] = output
			}

			if received > 0 || spent > 0 {
				direction := "self_or_mixed"
				if received > 0 && spent == 0 {
					direction = "received"
				} else if spent > 0 && received == 0 {
					direction = "sent"
				}

				history = append(history, AddressHistoryItem{
					Height:    block.Height,
					BlockHash: block.Hash,
					Timestamp: block.Timestamp,
					TxID:      txid,
					Direction: direction,
					Received:  received,
					Spent:     spent,
				})

				if received > math.MaxInt64-totalReceived || spent > math.MaxInt64-totalSpent {
					writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Address history total overflow"})
					return
				}
				totalReceived += received
				totalSpent += spent
			}
		}
	}

	var balance int64
	utxoCount := 0
	for _, entry := range db.UTXOs {
		if entry.Output.Address == address {
			if entry.Output.Value > math.MaxInt64-balance {
				writeJSON(w, http.StatusInternalServerError, ErrorResponse{Status: "error", Error: "Address balance overflow"})
				return
			}
			balance += entry.Output.Value
			utxoCount++
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"verification_status": "verified",
		"address":             address,
		"balance_duf":         balance,
		"utxo_count":          utxoCount,
		"total_received_duf":  totalReceived,
		"total_spent_duf":     totalSpent,
		"transaction_count":   len(history),
		"history":             history,
	})
}

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("/v1/chain/stats", methodGET(statsHandler))
	mux.HandleFunc("/v1/chain/blocks", methodGET(blocksHandler))
	mux.HandleFunc("/v1/chain/blocks/", methodGET(blockDetailHandler))
	mux.HandleFunc("/v1/chain/transactions/", methodGET(transactionHandler))
	mux.HandleFunc("/v1/chain/addresses/", methodGET(addressHandler))

	server := &http.Server{
		Addr:              listenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Println("docufank verified read-only bridge:", listenAddress)
	log.Println("Database:", defaultDatabase)
	log.Println("Explorer endpoints:")
	log.Println("  /v1/chain/stats")
	log.Println("  /v1/chain/blocks")
	log.Println("  /v1/chain/blocks/{height-or-hash}")
	log.Println("  /v1/chain/transactions/{txid}")
	log.Println("  /v1/chain/addresses/{address}")

	log.Fatal(server.ListenAndServe())
}
