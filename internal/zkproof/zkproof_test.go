package zkproof

import (
	"errors"
	"testing"
)

func TestProveAndVerify(t *testing.T) {
	kp, err := NewKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	proof, err := Prove(kp)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(proof, kp.PublicX, kp.PublicY); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestVerifyRejectsTamperedResponse(t *testing.T) {
	kp, _ := NewKeyPair()
	proof, _ := Prove(kp)
	proof.Response.Add(proof.Response, bigOne())
	if err := Verify(proof, kp.PublicX, kp.PublicY); err == nil {
		t.Fatal("expected error")
	}
}

func TestVerifyRejectsWrongKey(t *testing.T) {
	kp1, _ := NewKeyPair()
	kp2, _ := NewKeyPair()
	proof, _ := Prove(kp1)
	if err := Verify(proof, kp2.PublicX, kp2.PublicY); err == nil {
		t.Fatal("expected error")
	}
}

func bigOne() *bigInt { return bigNew(1) }
