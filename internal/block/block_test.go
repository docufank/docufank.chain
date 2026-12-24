package block

import "testing"

func TestCalculateHashDeterministic(t *testing.T) {
	b := New(1, "prev", "dochash", 0)
	if b.Hash == "" {
		t.Fatal("hash is empty")
	}
	if b.Hash != b.CalculateHash() {
		t.Fatal("hash not deterministic")
	}
}

func TestHashChangesWithFields(t *testing.T) {
	a := New(1, "prev", "doc-a", 0)
	b := New(1, "prev", "doc-b", 0)
	if a.Hash == b.Hash {
		t.Fatal("different doc hash should produce different block hash")
	}

	c := New(1, "prev", "doc-a", 1)
	if a.Hash == c.Hash {
		t.Fatal("different nonce should produce different block hash")
	}
}

func TestHashChangesWithSigner(t *testing.T) {
	a := New(1, "prev", "doc-a", 0)
	b := New(1, "prev", "doc-a", 0)
	b.Signer = "some-public-key"
	if a.Hash == b.CalculateHash() {
		t.Fatal("different signer should produce different block hash")
	}
}
