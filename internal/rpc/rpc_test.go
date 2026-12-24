package rpc

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/mempool"
	"github.com/docufank/docufank.chain/internal/tx"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	c := chain.NewWithAlloc(map[string]int64{"df1alice": 1000})
	return &Server{
		Chain:       c,
		Mempool:     mempool.New(),
		ChainFile:   filepath.Join(dir, "chain.json"),
		MempoolFile: filepath.Join(dir, "mempool.json"),
	}
}

func call(t *testing.T, s *Server, method string, params interface{}) map[string]interface{} {
	t.Helper()
	body, _ := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

func TestGetBlockCount(t *testing.T) {
	s := newTestServer(t)
	resp := call(t, s, "getblockcount", nil)
	if resp["result"].(float64) != 1 {
		t.Fatalf("expected 1 block, got %v", resp["result"])
	}
}

func TestGetBalance(t *testing.T) {
	s := newTestServer(t)
	resp := call(t, s, "getbalance", map[string]string{"address": "df1alice"})
	result := resp["result"].(map[string]interface{})
	if result["balance"].(float64) != 1000 {
		t.Fatalf("expected balance 1000, got %v", result["balance"])
	}
}

func TestSendRawTransaction(t *testing.T) {
	s := newTestServer(t)
	kp, _ := crypto.GenerateKeyPair()
	tr := tx.Transaction{
		From:       "df1alice",
		FromPublic: kp.Public,
		To:         "df1bob",
		Amount:     10,
		Nonce:      0,
	}
	tr.Sign(kp.Private)
	resp := call(t, s, "sendrawtransaction", tr)
	if resp["error"] != nil {
		t.Fatalf("unexpected error: %v", resp["error"])
	}
	if len(s.Mempool.Txs) != 1 {
		t.Fatalf("expected 1 tx in mempool, got %d", len(s.Mempool.Txs))
	}
}

func TestUnknownMethod(t *testing.T) {
	s := newTestServer(t)
	resp := call(t, s, "doesnotexist", nil)
	if resp["error"] == nil {
		t.Fatal("expected error for unknown method")
	}
}
