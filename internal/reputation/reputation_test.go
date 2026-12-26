package reputation

import (
	"testing"
	"time"
)

func TestInitialScore(t *testing.T) {
	tr, _ := New(Config{Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	if s := tr.Score("peer-a"); s != 50 {
		t.Fatalf("initial score = %v, want 50", s)
	}
}

func TestReportAdjustsScore(t *testing.T) {
	tr, _ := New(Config{Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	tr.Report("peer-a", 10)
	if s := tr.Score("peer-a"); s != 60 {
		t.Fatalf("score = %v, want 60", s)
	}
	tr.Report("peer-a", -20)
	if s := tr.Score("peer-a"); s != 40 {
		t.Fatalf("score = %v, want 40", s)
	}
}

func TestScoreClamped(t *testing.T) {
	tr, _ := New(Config{Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	tr.Report("peer-a", 1000)
	if s := tr.Score("peer-a"); s != 100 {
		t.Fatalf("score = %v, want 100 (clamped)", s)
	}
	tr.Report("peer-a", -1000)
	if s := tr.Score("peer-a"); s != 0 {
		t.Fatalf("score = %v, want 0 (clamped)", s)
	}
}

func TestDecayTowardInitial(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	tr, _ := New(Config{
		DecayHalfLife: time.Hour,
		Now:           func() time.Time { return now },
	})
	tr.Report("peer-a", 50)
	// After 1 half-life, score should be half-way between 50 and 100 = 75.
	now = now.Add(time.Hour)
	if s := tr.Score("peer-a"); s < 74 || s > 76 {
		t.Fatalf("score = %v, want ~75", s)
	}
}

func TestTop(t *testing.T) {
	tr, _ := New(Config{Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	tr.Report("peer-a", 30)
	tr.Report("peer-b", 10)
	tr.Report("peer-c", 20)
	top := tr.Top(2)
	if len(top) != 2 || top[0].Peer != "peer-a" || top[1].Peer != "peer-c" {
		t.Fatalf("top = %+v", top)
	}
}
