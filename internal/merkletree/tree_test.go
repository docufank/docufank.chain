package merkletree

import "testing"

func TestAppendAndRoot(t *testing.T) {
	tr := New()
	for _, s := range []string{"a", "b", "c", "d"} {
		tr.Append([]byte(s))
	}
	if tr.Len() != 4 {
		t.Fatalf("len=%d", tr.Len())
	}
	if tr.Root() == (Hash{}) {
		t.Fatal("root is zero")
	}
}

func TestProveAndVerify(t *testing.T) {
	tr := New()
	for _, s := range []string{"a", "b", "c", "d"} {
		tr.Append([]byte(s))
	}
	root := tr.Root()
	for i := 0; i < 4; i++ {
		p, err := tr.Prove(i)
		if err != nil {
			t.Fatalf("prove %d: %v", i, err)
		}
		if err := Verify(p, root); err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
	}
}

func TestVerifyRejectsTamperedRoot(t *testing.T) {
	tr := New()
	tr.Append([]byte("a"))
	root := tr.Root()
	root := New().Root()
	tr := New()
	tr.Append([]byte("a"))
	p, _ := tr.Prove(0)
	bad := root
	bad[0] ^= 0xff
	if err := Verify(p, bad); err == nil {
		t.Fatal("expected error")
	}
}

func TestVerifyRejectsTamperedLeaf(t *testing.T) {
	tr := New()
	tr.Append([]byte("a"))
	tr.Append([]byte("b"))
	p, _ := tr.Prove(0)
	p.Leaf[0] ^= 0xff
	if err := Verify(p, tr.Root()); err == nil {
		t.Fatal("expected error")
	}
}
