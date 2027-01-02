package p2p_utxo

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
)

const testExchangeToken = "test-exchange-api-token-at-least-32-bytes"

func newTestExchangeHandler(t *testing.T) http.Handler {
	t.Helper()
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	node, err := NewNode(db, filepath.Join(t.TempDir(), "chain-v2.json"), nil)
	if err != nil {
		t.Fatalf("create V2 node: %v", err)
	}
	t.Cleanup(func() { _ = node.Close() })
	handler, err := NewExchangeAPIHandler(node, testExchangeToken)
	if err != nil {
		t.Fatalf("create exchange API handler: %v", err)
	}
	return handler
}

func TestExchangeAPIRequiresAuthentication(t *testing.T) {
	handler := newTestExchangeHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/v1/exchange/chain", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestExchangeAPIHealthAndNetwork(t *testing.T) {
	handler := newTestExchangeHandler(t)

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"ok":true`) {
		t.Fatalf("health response = %d %s", health.Code, health.Body.String())
	}

	request := httptest.NewRequest(http.MethodGet, "/v1/exchange/network", nil)
	request.Header.Set("Authorization", "Bearer "+testExchangeToken)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("network status = %d, body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), NetworkID) {
		t.Fatalf("network response does not identify network: %s", response.Body.String())
	}
}

func TestExchangeAPIChainAndGenesisBlock(t *testing.T) {
	handler := newTestExchangeHandler(t)

	for _, path := range []string{"/v1/exchange/chain", "/v1/exchange/block/0"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+testExchangeToken)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", path, response.Code, response.Body.String())
		}
	}
}

func TestExchangeAPIRejectsInvalidBlockHeightAndAddress(t *testing.T) {
	handler := newTestExchangeHandler(t)

	for _, path := range []string{"/v1/exchange/block/not-a-height", "/v1/exchange/address/not-an-address/utxos"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+testExchangeToken)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want %d; body = %s", path, response.Code, http.StatusBadRequest, response.Body.String())
		}
	}
}


func TestExchangeAPIReadinessProbe(t *testing.T) {
	handler := newTestExchangeHandler(t)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ready":true`) {
		t.Fatalf("readiness response = %d %s", response.Code, response.Body.String())
	}
}

