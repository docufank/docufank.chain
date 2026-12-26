package htlc

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func TestClaimBeforeTimeout(t *testing.T) {
	preimage := []byte("secret")
	hash := sha256.Sum256(preimage)
	now := time.Unix(1700000000, 0).UTC()
	c, err := New("alice", "bob", 100, hash, now.Add(time.Hour), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Claim(preimage); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if c.Status() != StateClaimed {
		t.Fatalf("state=%s", c.Status())
	}
}

func TestClaimAfterTimeout(t *testing.T) {
	preimage := []byte("secret")
	hash := sha256.Sum256(preimage)
	now := time.Unix(1700000000, 0).UTC()
	timeout := now.Add(-time.Second)
	c, _ := New("alice", "bob", 100, hash, timeout, func() time.Time { return now })
	if err := c.Claim(preimage); !errors.Is(err, ErrTimeout) {
		t.Fatalf("want timeout, got %v", err)
	}
}

func TestRefundAfterTimeout(t *testing.T) {
	hash := sha256.Sum256([]byte("x"))
	now := time.Unix(1700000000, 0).UTC()
	timeout := now.Add(-time.Second)
	c, _ := New("alice", "bob", 100, hash, timeout, func() time.Time { return now })
	if err := c.Refund(); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if c.Status() != StateRefunded {
		t.Fatalf("state=%s", c.Status())
	}
}

func TestBadPreimage(t *testing.T) {
	hash := sha256.Sum256([]byte("secret"))
	now := time.Unix(1700000000, 0).UTC()
	c, _ := New("alice", "bob", 100, hash, now.Add(time.Hour), func() time.Time { return now })
	if err := c.Claim([]byte("wrong")); !errors.Is(err, ErrBadPreimage) {
		t.Fatalf("want bad preimage, got %v", err)
	}
}
