package contractaudit

import "testing"

func TestAppendAndVerify(t *testing.T) {
	l := New()
	for i := 0; i < 5; i++ {
		if _, err := l.Append("alice", "transfer", []byte("args"), []byte("ok"), 21000); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if l.Len() != 5 {
		t.Fatalf("len=%d", l.Len())
	}
	if err := l.Verify(); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestTamperDetected(t *testing.T) {
	l := New()
	for i := 0; i < 3; i++ {
		l.Append("alice", "transfer", []byte("a"), []byte("ok"), 21000)
	}
	l.mu.Lock()
	l.entries[1].Function = "evil"
	l.mu.Unlock()
	if err := l.Verify(); err == nil {
		t.Fatal("expected tamper error")
	}
}

func TestRejectsEmptyCaller(t *testing.T) {
	l := New()
	if _, err := l.Append("", "f", nil, nil, 0); err == nil {
		t.Fatal("expected error")
	}
}
