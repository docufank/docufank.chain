package p2p_utxo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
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


func TestMiningAPIEndToEndAndInvalidSolutionCanRetry(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(db, filepath.Join(t.TempDir(), "chain-v2.json"), storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	const token = "test-mining-api-token-0123456789abcdef"
	handler, err := NewMiningAPIHandler(node, token)
	if err != nil {
		t.Fatal(err)
	}
	minerAddress := utxoblock.GenesisWalletAddress
	templateBody, _ := json.Marshal(templateRequest{MinerAddress: minerAddress})
	templateRequest := httptest.NewRequest(http.MethodPost, "/v1/mining/template", bytes.NewReader(templateBody))
	templateRequest.Header.Set("Authorization", "Bearer "+token)
	templateResponseRecorder := httptest.NewRecorder()
	handler.ServeHTTP(templateResponseRecorder, templateRequest)
	if templateResponseRecorder.Code != http.StatusOK {
		t.Fatalf("template status=%d body=%s", templateResponseRecorder.Code, templateResponseRecorder.Body.String())
	}
	var response templateResponse
	if err := json.Unmarshal(templateResponseRecorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.JobID == "" || response.NetworkID != NetworkID {
		t.Fatalf("invalid template metadata: %+v", response)
	}
	if len(response.Template.Transactions) == 0 || !response.Template.Transactions[0].Coinbase {
		t.Fatal("template does not begin with coinbase")
	}
	wantReward, err := monetary.Subsidy(int(response.Template.Height))
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Template.Transactions[0].Outputs[0]; got.Address != minerAddress || got.Value != wantReward {
		t.Fatalf("coinbase output=%+v, want address %s and reward %d", got, minerAddress, wantReward)
	}

	submit := func(nonce uint64, hash string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(submitRequest{JobID: response.JobID, Nonce: nonce, Hash: hash})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/v1/mining/submit", bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	invalid := submit(0, strings.Repeat("0", 64))
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid solution status=%d body=%s", invalid.Code, invalid.Body.String())
	}

	candidate := response.Template
	if err := candidate.Mine(); err != nil {
		t.Fatal(err)
	}
	accepted := submit(candidate.Nonce, candidate.Hash)
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("valid solution status=%d body=%s", accepted.Code, accepted.Body.String())
	}
	if node.Height() != response.Template.Height {
		t.Fatalf("node height=%d, want %d", node.Height(), response.Template.Height)
	}
	if _, _, err := storage.LoadV2Verified(filepath.Join(filepath.Dir(node.path), "chain-v2.json"), storage.ConsensusDifficultyRuleV2); err != nil {
		t.Fatalf("accepted block did not persist as a valid V2 chain: %v", err)
	}
}
