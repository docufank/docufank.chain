package crypto

import "testing"

func TestGenerateKeyPair(t *testing.T) {
	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen error: %v", err)
	}
	if len(kp.Public) != 64 {
		t.Fatalf("public key should be 64 hex chars, got %d", len(kp.Public))
	}
	if len(kp.Private) != 128 {
		t.Fatalf("private key should be 128 hex chars, got %d", len(kp.Private))
	}
}

func TestSignAndVerify(t *testing.T) {
	kp, _ := GenerateKeyPair()
	msg := "hello docufank"
	sig, err := Sign(kp.Private, msg)
	if err != nil {
		t.Fatalf("sign error: %v", err)
	}
	if !Verify(kp.Public, msg, sig) {
		t.Fatal("verify should succeed for valid signature")
	}
}

func TestVerifyFailsForWrongMessage(t *testing.T) {
	kp, _ := GenerateKeyPair()
	sig, _ := Sign(kp.Private, "msg-a")
	if Verify(kp.Public, "msg-b", sig) {
		t.Fatal("verify should fail for different message")
	}
}

func TestVerifyFailsForWrongKey(t *testing.T) {
	kp1, _ := GenerateKeyPair()
	kp2, _ := GenerateKeyPair()
	sig, _ := Sign(kp1.Private, "msg")
	if Verify(kp2.Public, "msg", sig) {
		t.Fatal("verify should fail for different public key")
	}
}

func TestVerifyFailsForInvalidHex(t *testing.T) {
	if Verify("not-hex", "msg", "also-not-hex") {
		t.Fatal("verify should fail for invalid hex")
	}
}


func TestKeyPairFromPrivateBytes(t *testing.T) {
	original, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	input := []byte(original.Private)
	imported, err := KeyPairFromPrivateBytes(input)
	if err != nil {
		t.Fatalf("import private key bytes: %v", err)
	}
	if imported.Private != original.Private || imported.Public != original.Public {
		t.Fatal("imported key pair does not match original")
	}
}
