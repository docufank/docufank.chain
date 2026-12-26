package quantumdefense

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestObserveQuarantinesPeerAtThreshold(t *testing.T) {
	var audit bytes.Buffer
	g := New(Config{Window: time.Minute, MaxEvents: 3, QuarantineDuration: time.Minute, MaxPeers: 10}, &audit)
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		decision, err := g.Observe("192.0.2.10:9000", ThreatMalformedMessage)
		if err != nil || !decision.Allowed {
			t.Fatalf("event %d: decision=%+v err=%v", i, decision, err)
		}
	}
	decision, err := g.Observe("192.0.2.10:9000", ThreatProtocolViolation)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != "quarantined" {
		t.Fatalf("expected quarantine, got %+v", decision)
	}
	if active, until := g.IsQuarantined("192.0.2.10:9000"); !active || !until.Equal(now.Add(time.Minute)) {
		t.Fatalf("expected active quarantine, active=%v until=%v", active, until)
	}
	decision, err = g.Observe("192.0.2.10:9000", ThreatInvalidSignature)
	if err != nil || decision.Allowed {
		t.Fatalf("quarantined peer must be denied: %+v %v", decision, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(audit.Bytes()))
	events := 0
	for {
		var event Event
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		events++
	}
	if events != 4 {
		t.Fatalf("expected 4 audit events, got %d", events)
	}
}

func TestWindowExpiresAndPeerCanBeObservedAgain(t *testing.T) {
	g := New(Config{Window: time.Minute, MaxEvents: 2, QuarantineDuration: time.Minute}, nil)
	now := time.Now().UTC()
	g.now = func() time.Time { return now }
	first, err := g.Observe("peer-a", ThreatExcessiveRequests)
	if err != nil || !first.Allowed {
		t.Fatalf("first observation: %+v %v", first, err)
	}
	now = now.Add(2 * time.Minute)
	second, err := g.Observe("peer-a", ThreatExcessiveRequests)
	if err != nil || !second.Allowed {
		t.Fatalf("window should reset: %+v %v", second, err)
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	g := New(Config{}, nil)
	if _, err := g.Observe("", ThreatMalformedMessage); err == nil {
		t.Fatal("expected empty peer error")
	}
	if _, err := g.Observe("peer", ThreatClass("unknown")); err == nil {
		t.Fatal("expected threat class error")
	}
}

func TestReleaseClearsQuarantineState(t *testing.T) {
	g := New(Config{MaxEvents: 1}, nil)
	if decision, err := g.Observe("peer-b", ThreatInvalidSignature); err != nil || decision.Allowed {
		t.Fatalf("expected immediate quarantine: %+v %v", decision, err)
	}
	if !g.Release("peer-b") {
		t.Fatal("expected peer release")
	}
	if active, _ := g.IsQuarantined("peer-b"); active {
		t.Fatal("peer remains quarantined")
	}
}
