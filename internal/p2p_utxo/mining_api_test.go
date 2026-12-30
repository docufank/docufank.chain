package p2p_utxo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewMiningAPIHandlerRequiresStrongToken(t *testing.T) {
	if _, err := NewMiningAPIHandler(&Node{}, "short"); err == nil {
		t.Fatal("expected short token rejection")
	}
	if _, err := NewMiningAPIHandler(nil, strings.Repeat("x", 32)); err == nil {
		t.Fatal("expected nil node rejection")
	}
}

func TestMiningAPIHealthRequiresBearerToken(t *testing.T) {
	token := strings.Repeat("t", 48)
	handler, err := NewMiningAPIHandler(&Node{}, token)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/health", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d", unauthorized.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	authorized := httptest.NewRecorder()
	handler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("authorized status=%d body=%s", authorized.Code, authorized.Body.String())
	}
	if !strings.Contains(authorized.Body.String(), NetworkID) {
		t.Fatalf("missing network ID: %s", authorized.Body.String())
	}
}

func TestMiningAPIRejectsUnknownJSONFields(t *testing.T) {
	token := strings.Repeat("t", 48)
	handler, err := NewMiningAPIHandler(&Node{}, token)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/mining/template", strings.NewReader(`{"miner_address":"x","unexpected":true}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
