package p2p_utxo

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/wallet"
)

// ExchangeAPI exposes read-only UTXO V2 data for exchange deposit watchers.
// It deliberately has no wallet, signing, withdrawal, or private-key methods.
// Bind behind TLS/mTLS and a rate-limited gateway; do not expose this handler
// directly to the public Internet.
type ExchangeAPI struct {
	node    *Node
	token   string
	indexer *ExchangeIndexer
}

type exchangeChainInfo struct {
	NetworkID   string `json:"network_id"`
	Protocol    uint32 `json:"protocol_version"`
	GenesisHash string `json:"genesis_hash"`
	Height      uint64 `json:"height"`
	BestBlock   string `json:"best_block_hash"`
	UTXOCount   int    `json:"utxo_count"`
	TotalIssued int64  `json:"total_issued_duf"`
}

type exchangeBlockResponse struct {
	Block         utxoblock.BlockV2 `json:"block"`
	Confirmations uint64            `json:"confirmations"`
}

type exchangeTransactionResponse struct {
	TxID          string           `json:"txid"`
	Transaction   utxo.Transaction `json:"transaction"`
	BlockHash     string           `json:"block_hash"`
	BlockHeight   uint64           `json:"block_height"`
	Confirmations uint64           `json:"confirmations"`
}

type exchangeAddressUTXO struct {
	OutPoint utxo.OutPoint `json:"outpoint"`
	Output   utxo.TxOutput `json:"output"`
}

func NewExchangeAPIHandler(node *Node, token string) (http.Handler, error) {
	if node == nil {
		return nil, errors.New("exchange API node is nil")
	}
	if len(token) < 32 {
		return nil, errors.New("exchange API token must contain at least 32 characters")
	}

	indexer, err := NewExchangeIndexer(node.path + ".exchange-index.json")
	if err != nil {
		return nil, err
	}
	api := &ExchangeAPI{node: node, token: token, indexer: indexer}
	node.mu.RLock()
	initialBlocks := append([]utxoblock.BlockV2(nil), node.db.Blocks...)
	genesisHash := node.db.GenesisHash
	node.mu.RUnlock()
	if err := indexer.Sync(genesisHash, initialBlocks); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", api.health)
	mux.HandleFunc("GET /v1/exchange/network", api.network)
	mux.HandleFunc("GET /v1/exchange/chain", api.chain)
	mux.HandleFunc("GET /v1/exchange/block/{height}", api.block)
	mux.HandleFunc("GET /v1/exchange/transaction/{txid}", api.transaction)
	mux.HandleFunc("GET /v1/exchange/address/{address}/utxos", api.addressUTXOs)
	return exchangeReadSecurityHeaders(mux), nil
}

func exchangeReadSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (a *ExchangeAPI) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	value = strings.TrimPrefix(value, prefix)
	return len(value) == len(a.token) &&
		subtle.ConstantTimeCompare([]byte(value), []byte(a.token)) == 1
}

func (a *ExchangeAPI) requireAuth(w http.ResponseWriter, r *http.Request) bool {
	if a.authorized(r) {
		return true
	}
	writeExchangeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	return false
}

func (a *ExchangeAPI) health(w http.ResponseWriter, _ *http.Request) {
	writeExchangeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "docufank-utxo-v2-exchange-read-api"})
}

func (a *ExchangeAPI) network(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuth(w, r) {
		return
	}
	writeExchangeJSON(w, http.StatusOK, map[string]any{
		"network_id":       NetworkID,
		"protocol_version": ProtocolVersion,
		"genesis_hash":     utxoblock.GenesisHashV2,
		"address_prefix":   "df1",
		"base_unit":        "duf",
		"units_per_docu":   100000000,
	})
}

func (a *ExchangeAPI) chain(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuth(w, r) {
		return
	}
	a.node.mu.RLock()
	defer a.node.mu.RUnlock()
	if a.node.db == nil || len(a.node.db.Blocks) == 0 {
		writeExchangeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "chain unavailable"})
		return
	}
	tip := a.node.db.Blocks[len(a.node.db.Blocks)-1]
	writeExchangeJSON(w, http.StatusOK, exchangeChainInfo{
		NetworkID:   NetworkID,
		Protocol:    ProtocolVersion,
		GenesisHash: a.node.db.GenesisHash,
		Height:      tip.Height,
		BestBlock:   tip.Hash,
		UTXOCount:   len(a.node.db.UTXOs),
		TotalIssued: a.node.db.TotalIssued,
	})
}

func (a *ExchangeAPI) block(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuth(w, r) {
		return
	}
	height, err := strconv.ParseUint(r.PathValue("height"), 10, 64)
	if err != nil {
		writeExchangeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid block height"})
		return
	}
	a.node.mu.RLock()
	defer a.node.mu.RUnlock()
	if a.node.db == nil || height >= uint64(len(a.node.db.Blocks)) {
		writeExchangeJSON(w, http.StatusNotFound, map[string]string{"error": "block not found"})
		return
	}
	tip := uint64(len(a.node.db.Blocks) - 1)
	writeExchangeJSON(w, http.StatusOK, exchangeBlockResponse{
		Block:         a.node.db.Blocks[height],
		Confirmations: tip - height + 1,
	})
}

func (a *ExchangeAPI) transaction(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuth(w, r) {
		return
	}
	txid := strings.ToLower(r.PathValue("txid"))
	decoded, err := hex.DecodeString(txid)
	if err != nil || len(decoded) != 32 {
		writeExchangeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid transaction ID"})
		return
	}
	a.node.mu.RLock()
	if a.node.db == nil || len(a.node.db.Blocks) == 0 {
		a.node.mu.RUnlock()
		writeExchangeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "chain unavailable"})
		return
	}
	blocks := append([]utxoblock.BlockV2(nil), a.node.db.Blocks...)
	genesisHash := a.node.db.GenesisHash
	tip := uint64(len(blocks) - 1)
	a.node.mu.RUnlock()
	if err := a.indexer.Sync(genesisHash, blocks); err != nil {
		writeExchangeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "transaction index unavailable"})
		return
	}
	record, ok := a.indexer.Transaction(txid)
	if !ok {
		writeExchangeJSON(w, http.StatusNotFound, map[string]string{"error": "transaction not found in active chain"})
		return
	}
	writeExchangeJSON(w, http.StatusOK, exchangeTransactionResponse{
		TxID:          txid,
		Transaction:   record.Transaction,
		BlockHash:     record.BlockHash,
		BlockHeight:   record.BlockHeight,
		Confirmations: tip - record.BlockHeight + 1,
	})
}

func (a *ExchangeAPI) addressUTXOs(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuth(w, r) {
		return
	}
	address := r.PathValue("address")
	if !wallet.IsValidAddress(address) {
		writeExchangeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid DOCUFANK address"})
		return
	}
	a.node.mu.RLock()
	if a.node.db == nil || len(a.node.db.Blocks) == 0 {
		a.node.mu.RUnlock()
		writeExchangeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "chain unavailable"})
		return
	}
	blocks := append([]utxoblock.BlockV2(nil), a.node.db.Blocks...)
	genesisHash := a.node.db.GenesisHash
	a.node.mu.RUnlock()
	if err := a.indexer.Sync(genesisHash, blocks); err != nil {
		writeExchangeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "address index unavailable"})
		return
	}
	entries := make([]exchangeAddressUTXO, 0)
	var total int64
	for outpoint, output := range a.indexer.AddressUTXOs(address) {
		entries = append(entries, exchangeAddressUTXO{OutPoint: outpoint, Output: output})
		if output.Value > 0 && total <= int64(^uint64(0)>>1)-output.Value {
			total += output.Value
		} else {
			writeExchangeJSON(w, http.StatusInternalServerError, map[string]string{"error": "address balance overflow"})
			return
		}
	}
	writeExchangeJSON(w, http.StatusOK, map[string]any{
		"address":     address,
		"utxo_count":  len(entries),
		"balance_duf": total,
		"utxos":       entries,
	})
}

func writeExchangeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// NewExchangeNodeHandler is a convenience constructor for a node-backed
// read-only API. The database is validated by NewNode before serving requests.
func NewExchangeNodeHandler(db *storage.DatabaseV2, databasePath string, rule storage.DifficultyRuleV2, token string) (http.Handler, *Node, error) {
	node, err := NewNode(db, databasePath, rule)
	if err != nil {
		return nil, nil, err
	}
	handler, err := NewExchangeAPIHandler(node, token)
	if err != nil {
		_ = node.Close()
		return nil, nil, err
	}
	return handler, node, nil
}
