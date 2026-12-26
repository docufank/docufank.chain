package corruptiontrace

import (
	"errors"
	"testing"
	"time"
)

func mustTime() time.Time { return time.Unix(1700000000, 0).UTC() }

func TestAddAndDegree(t *testing.T) {
	g := NewGraph()
	if err := g.AddTransfer(Transfer{From: "A", To: "B", Amount: 100, Timestamp: mustTime(), TxHash: "0x1"}); err != nil {
		t.Fatal(err)
	}
	if g.OutDegree("A") != 1 || g.InDegree("B") != 1 {
		t.Fatalf("degrees wrong: out=%d in=%d", g.OutDegree("A"), g.InDegree("B"))
	}
}

func TestRejectsInvalidTransfer(t *testing.T) {
	g := NewGraph()
	if err := g.AddTransfer(Transfer{From: "", To: "B", Amount: 1, Timestamp: mustTime()}); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatalf("expected invalid, got %v", err)
	}
	if err := g.AddTransfer(Transfer{From: "A", To: "B", Amount: 0, Timestamp: mustTime()}); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatalf("expected invalid amount, got %v", err)
	}
}

func TestFindPathsSimpleChain(t *testing.T) {
	g := NewGraph()
	now := mustTime()
	g.AddTransfer(Transfer{From: "A", To: "B", Amount: 100, Timestamp: now})
	g.AddTransfer(Transfer{From: "B", To: "C", Amount: 90, Timestamp: now})
	g.AddTransfer(Transfer{From: "C", To: "D", Amount: 80, Timestamp: now})
	paths, err := g.FindPaths("A", "D", 10, 10)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("want 1 path, got %d", len(paths))
	}
	if paths[0].MinAmount != 80 {
		t.Fatalf("min amount = %d, want 80", paths[0].MinAmount)
	}
	if len(paths[0].Addresses) != 4 {
		t.Fatalf("addresses = %v", paths[0].Addresses)
	}
}

func TestFindPathsNoPath(t *testing.T) {
	g := NewGraph()
	g.AddTransfer(Transfer{From: "A", To: "B", Amount: 1, Timestamp: mustTime()})
	g.AddTransfer(Transfer{From: "C", To: "D", Amount: 1, Timestamp: mustTime()})
	_, err := g.FindPaths("A", "D", 10, 10)
	if !errors.Is(err, ErrNoPath) {
		t.Fatalf("expected no path, got %v", err)
	}
}

func TestFindPathsAvoidsCycles(t *testing.T) {
	g := NewGraph()
	now := mustTime()
	g.AddTransfer(Transfer{From: "A", To: "B", Amount: 1, Timestamp: now})
	g.AddTransfer(Transfer{From: "B", To: "A", Amount: 1, Timestamp: now})
	g.AddTransfer(Transfer{From: "B", To: "C", Amount: 1, Timestamp: now})
	paths, err := g.FindPaths("A", "C", 10, 10)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("want 1 path, got %d", len(paths))
	}
}

func TestDetectFanOut(t *testing.T) {
	g := NewGraph()
	now := mustTime()
	for _, to := range []string{"B", "C", "D", "E", "F"} {
		g.AddTransfer(Transfer{From: "A", To: to, Amount: 10, Timestamp: now})
	}
	findings := g.DetectPatterns(5, 0)
	var fanOut int
	for _, f := range findings {
		if f.Pattern == PatternFanOut {
			fanOut++
		}
	}
	if fanOut != 1 {
		t.Fatalf("want 1 fan_out, got %d (findings=%+v)", fanOut, findings)
	}
}

func TestDetectFanIn(t *testing.T) {
	g := NewGraph()
	now := mustTime()
	for _, from := range []string{"B", "C", "D", "E", "F"} {
		g.AddTransfer(Transfer{From: from, To: "A", Amount: 10, Timestamp: now})
	}
	findings := g.DetectPatterns(5, 0)
	var fanIn int
	for _, f := range findings {
		if f.Pattern == PatternFanIn {
			fanIn++
		}
	}
	if fanIn != 1 {
		t.Fatalf("want 1 fan_in, got %d", fanIn)
	}
}

func TestDetectLargeFlow(t *testing.T) {
	g := NewGraph()
	g.AddTransfer(Transfer{From: "A", To: "B", Amount: 500_000, Timestamp: mustTime()})
	findings := g.DetectPatterns(5, 100_000)
	found := false
	for _, f := range findings {
		if f.Pattern == PatternLargeFlow {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected large_flow finding, got %+v", findings)
	}
}

func TestRiskScore(t *testing.T) {
	g := NewGraph()
	now := mustTime()
	for _, from := range []string{"B", "C", "D", "E", "F"} {
		g.AddTransfer(Transfer{From: from, To: "A", Amount: 100, Timestamp: now})
	}
	score := g.RiskScore("A")
	if score < 25 {
		t.Fatalf("expected risk >= 25 for fan-in, got %d", score)
	}
	low := g.RiskScore("Z")
	if low != 0 {
		t.Fatalf("expected 0 for unknown, got %d", low)
	}
}

func TestTracerReconstruct(t *testing.T) {
	tr := NewTracer(nil)
	now := mustTime()
	tr.AddTransfer(Transfer{From: "src", To: "mid", Amount: 1000, Timestamp: now})
	tr.AddTransfer(Transfer{From: "mid", To: "dst", Amount: 900, Timestamp: now})
	paths, err := tr.Reconstruct("src", "dst", 10, 10)
	if err != nil {
		t.Fatalf("reconstruct: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("want 1 path, got %d", len(paths))
	}
}
