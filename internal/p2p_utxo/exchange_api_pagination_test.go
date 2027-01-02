package p2p_utxo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseExchangePageDefaultsAndBounds(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/v1/exchange/blocks", nil)
	limit, offset, err := parseExchangePage(request)
	if err != nil || limit != 25 || offset != 0 {
		t.Fatalf("defaults = (%d, %d, %v)", limit, offset, err)
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/exchange/blocks?limit=100&offset=12", nil)
	limit, offset, err = parseExchangePage(request)
	if err != nil || limit != 100 || offset != 12 {
		t.Fatalf("parsed page = (%d, %d, %v)", limit, offset, err)
	}
}

func TestParseExchangePageRejectsInvalidValues(t *testing.T) {
	for _, target := range []string{
		"/v1/exchange/blocks?limit=0",
		"/v1/exchange/blocks?limit=101",
		"/v1/exchange/blocks?limit=abc",
		"/v1/exchange/blocks?offset=-1",
		"/v1/exchange/blocks?offset=abc",
	} {
		request := httptest.NewRequest(http.MethodGet, target, nil)
		if _, _, err := parseExchangePage(request); err == nil {
			t.Fatalf("expected invalid pagination for %s", target)
		}
	}
}

func TestPageBoundsClampsAndHandlesLargeOffset(t *testing.T) {
	start, end := pageBounds(10, 5, 8)
	if start != 8 || end != 10 {
		t.Fatalf("bounds = (%d, %d), want (8, 10)", start, end)
	}
	start, end = pageBounds(10, 5, 100)
	if start != 10 || end != 10 {
		t.Fatalf("large offset bounds = (%d, %d), want (10, 10)", start, end)
	}
}

func TestExchangeAPIBlocksPagination(t *testing.T) {
	handler := newTestExchangeHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/v1/exchange/blocks?limit=1&offset=0", nil)
	request.Header.Set("Authorization", "Bearer "+testExchangeToken)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"total":1`) || !strings.Contains(response.Body.String(), `"limit":1`) {
		t.Fatalf("unexpected pagination response: %s", response.Body.String())
	}
}

func TestExchangeAPIAddressHistoryRejectsInvalidAddress(t *testing.T) {
	handler := newTestExchangeHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/v1/exchange/address/invalid/transactions?limit=10", nil)
	request.Header.Set("Authorization", "Bearer "+testExchangeToken)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}
