package p2p_utxo

import (
	"fmt"
	"testing"
	"time"
)

func TestAdaptiveDetectorRequiresRepeatedHighRateWindows(t *testing.T) {
	guard := newPeerGuard(8)
	now := time.Unix(10_000, 0)
	guard.now = func() time.Time { return now }

	guard.observeTraffic("192.0.2.80", 100)
	now = now.Add(anomalyWindowDuration)
	baseline := guard.observeTraffic("192.0.2.80", 100)
	if baseline.Suspicious {
		t.Fatal("baseline window must not be suspicious")
	}

	feedHighWindow := func() AnomalyObservation {
		for i := 0; i < 1000; i++ {
			guard.observeTraffic("192.0.2.80", 2048)
		}
		now = now.Add(anomalyWindowDuration)
		return guard.observeTraffic("192.0.2.80", 2048)
	}
	first := feedHighWindow()
	if first.Suspicious {
		t.Fatal("one anomalous window must not trigger quarantine")
	}
	second := feedHighWindow()
	if !second.Suspicious {
		t.Fatalf("expected repeated high-rate windows to be suspicious: %+v", second)
	}
	if second.Score < 0.5 {
		t.Fatalf("expected high anomaly score, got %v", second.Score)
	}
}

func TestAdaptiveDetectorRejectsInvalidTelemetry(t *testing.T) {
	guard := newPeerGuard(2)
	if got := guard.observeTraffic("", 10); got.Reason != "invalid_telemetry" {
		t.Fatalf("unexpected empty-IP result: %+v", got)
	}
	if got := guard.observeTraffic("192.0.2.81", -1); got.Reason != "invalid_telemetry" {
		t.Fatalf("unexpected negative-size result: %+v", got)
	}
}

func TestAdaptiveDetectorStateIsBoundedByPeerGuardCapacity(t *testing.T) {
	guard := newPeerGuard(1)
	now := time.Unix(20_000, 0)
	guard.now = func() time.Time { return now }

	for i := 0; i < maxTrackedIPs; i++ {
		ip := fmt.Sprintf("192.0.2.%d", i)
		if i >= 256 {
			ip = fmt.Sprintf("198.51.%d.%d", (i-256)/256, (i-256)%256)
		}
		if got := guard.observeTraffic(ip, 100); got.Reason == "telemetry_capacity" {
			t.Fatalf("capacity reached early at entry %d", i)
		}
	}
	if got := guard.observeTraffic("203.0.113.250", 100); got.Reason != "telemetry_capacity" {
		t.Fatalf("expected capacity result for an untracked IP, got %+v", got)
	}
	if len(guard.ips) != maxTrackedIPs {
		t.Fatalf("expected %d bounded entries, got %d", maxTrackedIPs, len(guard.ips))
	}
}
