package bridgev2

import "testing"

func TestValidNativeToFractalTransfer(t *testing.T) {
	transfer := Transfer{
		ID:                 "test-transfer-001",
		Nonce:              1,
		Direction:          NativeToFractal,
		Status:             StatusPending,
		AmountDUF:          100000000,
		SourceNetwork:      NetworkDocufank,
		DestinationNetwork: NetworkFractal,
	}

	if err := transfer.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestRejectInvalidAmount(t *testing.T) {
	transfer := Transfer{
		ID:                 "test-transfer-002",
		Nonce:              1,
		Direction:          NativeToFractal,
		Status:             StatusPending,
		AmountDUF:          0,
		SourceNetwork:      NetworkDocufank,
		DestinationNetwork: NetworkFractal,
	}

	if err := transfer.Validate(); err == nil {
		t.Fatal("expected invalid amount error")
	}
}

func TestRejectWrongNetwork(t *testing.T) {
	transfer := Transfer{
		ID:                 "test-transfer-003",
		Nonce:              1,
		Direction:          NativeToFractal,
		Status:             StatusPending,
		AmountDUF:          100000000,
		SourceNetwork:      NetworkFractal,
		DestinationNetwork: NetworkDocufank,
	}

	if err := transfer.Validate(); err == nil {
		t.Fatal("expected network mismatch error")
	}
}
