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

func newTestServerWithAlloc(t *testing.T, alloc map[string]int64) *Server {
	t.Helper()

	dir := t.TempDir()

	return &Server{
		Chain:       chain.NewWithAlloc(alloc),
		Mempool:     mempool.New(),
		ChainFile:   filepath.Join(dir, "chain.json"),
		MempoolFile: filepath.Join(dir, "mempool.json"),
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()

	return newTestServerWithAlloc(t, map[string]int64{
		"df1alice": 1000,
	})
}

func call(
	t *testing.T,
	s *Server,
	method string,
	params interface{},
) map[string]interface{} {
	t.Helper()

	body, err := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/",
		bytes.NewReader(body),
	)

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}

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

	resp := call(t, s, "getbalance", map[string]string{
		"address": "df1alice",
	})

	result := resp["result"].(map[string]interface{})

	if result["balance"].(float64) != 1000 {
		t.Fatalf("expected balance 1000, got %v", result["balance"])
	}
}

func TestSendRawTransaction(t *testing.T) {
	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	receiver, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	from := tx.AddressFromPublic(kp.Public)
	to := tx.AddressFromPublic(receiver.Public)

	s := newTestServerWithAlloc(t, map[string]int64{
		from: 1000,
	})

	tr := tx.Transaction{
		From:       from,
		FromPublic: kp.Public,
		To:         to,
		Amount:     10,
		Nonce:      0,
	}

	if err := tr.Sign(kp.Private); err != nil {
		t.Fatalf("sign transaction: %v", err)
	}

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
