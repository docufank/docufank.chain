package chain

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
)

func TestNewChainHasGenesis(t *testing.T) {
	c := New()
	if len(c.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(c.Blocks))
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("genesis chain should be valid: %v", err)
	}
}

func TestAddBlockLinksPrevHash(t *testing.T) {
	c := New()
	b := c.Add("doc-1")
	if b.PrevHash != c.Blocks[0].Hash {
		t.Fatal("new block prev hash should equal previous block hash")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("chain should be valid after add: %v", err)
	}
}

func TestAddSignedValidates(t *testing.T) {
	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	c := New()
	if _, err := c.AddSigned("doc-signed", kp.Private, 2); err != nil {
		t.Fatalf("add signed: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("chain with valid signature should be valid: %v", err)
	}
}

func TestValidateDetectsTamperedDocHash(t *testing.T) {
	c := New()
	c.Add("doc-1")
	c.Add("doc-2")
	c.Blocks[1].DocHash = "tampered"
	if err := c.Validate(); err == nil {
		t.Fatal("expected validation error after tampering doc hash")
	}
}

func TestValidateDetectsBrokenLink(t *testing.T) {
	c := New()
	c.Add("doc-1")
	c.Add("doc-2")
	c.Blocks[2].PrevHash = "wrong"
	if err := c.Validate(); err == nil {
		t.Fatal("expected validation error after breaking link")
	}
}

func TestValidateDetectsForgedSignature(t *testing.T) {
	kp1, _ := crypto.GenerateKeyPair()
	kp2, _ := crypto.GenerateKeyPair()
	c := New()
	if _, err := c.AddSigned("doc-signed", kp1.Private, 2); err != nil {
		t.Fatalf("add signed: %v", err)
	}
	// ganti signature dengan yang dibuat kunci lain
	sig, _ := crypto.Sign(kp2.Private, c.Blocks[1].Hash)
	c.Blocks[1].Signature = sig
	if err := c.Validate(); err == nil {
		t.Fatal("expected validation error for forged signature")
	}
}
