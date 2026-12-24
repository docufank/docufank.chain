package chain

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/crypto"
)

func TestNewChainHasGenesis(t *testing.T) {
	c := New()
	if len(c.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(c.Blocks))
	}
	if c.Blocks[0].Index != 0 {
		t.Fatalf("genesis index should be 0, got %d", c.Blocks[0].Index)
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
	prev := c.Blocks[len(c.Blocks)-1]
	tmp := block.New(len(c.Blocks), prev.Hash, "doc-signed", 0)
	tmp.Signer = kp.Public
	tmp.Hash = tmp.CalculateHash()
	sig, err := crypto.Sign(kp.Private, tmp.Hash)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	c.AddSigned("doc-signed", kp.Public, sig)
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

func TestValidateDetectsTamperedSigner(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	c := New()
	prev := c.Blocks[len(c.Blocks)-1]
	tmp := block.New(len(c.Blocks), prev.Hash, "doc-signed", 0)
	tmp.Signer = kp.Public
	tmp.Hash = tmp.CalculateHash()
	sig, _ := crypto.Sign(kp.Private, tmp.Hash)
	c.AddSigned("doc-signed", kp.Public, sig)

	c.Blocks[1].Signer = "someone-else"
	if err := c.Validate(); err == nil {
		t.Fatal("expected validation error after tampering signer")
	}
}

func TestValidateDetectsForgedSignature(t *testing.T) {
	kp1, _ := crypto.GenerateKeyPair()
	kp2, _ := crypto.GenerateKeyPair()
	c := New()
	prev := c.Blocks[len(c.Blocks)-1]
	tmp := block.New(len(c.Blocks), prev.Hash, "doc-signed", 0)
	tmp.Signer = kp1.Public
	tmp.Hash = tmp.CalculateHash()
	// tanda tangani dengan kunci yang salah
	sig, _ := crypto.Sign(kp2.Private, tmp.Hash)
	c.AddSigned("doc-signed", kp1.Public, sig)

	if err := c.Validate(); err == nil {
		t.Fatal("expected validation error for forged signature")
	}
}
