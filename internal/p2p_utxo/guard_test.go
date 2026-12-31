package p2p_utxo

import (
	"fmt"
	"testing"
	"time"
)

func TestPeerGuardEnforcesPerIPAndGlobalQuotas(t *testing.T) {
	guard := newPeerGuard(5)
	for i := 0; i < maxConnectionsPerIP; i++ {
		if err := guard.acquire("192.0.2.1"); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	if err := guard.acquire("192.0.2.1"); err == nil {
		t.Fatal("expected per-IP quota rejection")
	}
	if err := guard.acquire("192.0.2.2"); err != nil {
		t.Fatalf("second IP should be accepted: %v", err)
	}
}

func TestPeerGuardReleasesConnectionQuota(t *testing.T) {
	guard := newPeerGuard(1)
	if err := guard.acquire("192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err := guard.acquire("192.0.2.2"); err == nil {
		t.Fatal("expected global quota rejection")
	}
	guard.release("192.0.2.1")
	if err := guard.acquire("192.0.2.2"); err != nil {
		t.Fatalf("quota was not released: %v", err)
	}
}

func TestPeerGuardRateLimitRefills(t *testing.T) {
	guard := newPeerGuard(2)
	now := time.Unix(1000, 0)
	guard.now = func() time.Time { return now }
	state := guard.entry("192.0.2.3")
	state.tokens = 0
	for i := 0; i < 10; i++ {
		if guard.allowMessage("192.0.2.3") {
			t.Fatal("empty bucket unexpectedly allowed a message")
		}
	}
	now = now.Add(time.Second)
	if !guard.allowMessage("192.0.2.3") {
		t.Fatal("bucket did not refill")
	}
}

func TestPeerGuardTemporarilyBansRepeatedProtocolFailures(t *testing.T) {
	guard := newPeerGuard(2)
	for i := 0; i < failureBanThreshold; i++ {
		guard.recordFailure("192.0.2.4")
	}
	if err := guard.acquire("192.0.2.4"); err == nil {
		t.Fatal("expected temporary ban")
	}
}

func TestPeerGuardBoundsTrackedIPState(t *testing.T) {
	guard := newPeerGuard(2)
	now := time.Unix(2000, 0)
	guard.now = func() time.Time { return now }
	for i := 0; i < maxTrackedIPs; i++ {
		ip := fmt.Sprintf("192.0.2.%d", i)
		if err := guard.acquire(ip); err != nil {
			t.Fatalf("unexpected rejection at entry %d: %v", i, err)
		}
		guard.recordFailure(ip)
		guard.release(ip)
	}
	if err := guard.acquire("198.51.100.1"); err == nil {
		t.Fatal("expected bounded guard state to reject new IP")
	}
}
