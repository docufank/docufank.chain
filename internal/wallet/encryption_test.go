package wallet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const testWalletPassword = "docufank-test-password-2026"

func TestEncryptDecryptWallet(t *testing.T) {
	w := New()

	account, err := w.NewAccount("primary")
	if err != nil {
		t.Fatal(err)
	}

	encrypted, err := Encrypt(w, []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if len(encrypted) == 0 {
		t.Fatal("encrypted wallet is empty")
	}

	if contains(encrypted, []byte(account.Private)) {
		t.Fatal("private key appears in plaintext")
	}

	decrypted, err := Decrypt(encrypted, []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if len(decrypted.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(decrypted.Accounts))
	}

	got := decrypted.Accounts[0]

	if got.Address != account.Address {
		t.Fatal("address changed after encryption")
	}

	if got.Public != account.Public {
		t.Fatal("public key changed after encryption")
	}

	if got.Private != account.Private {
		t.Fatal("private key changed after encryption")
	}
}

func TestDecryptRejectsWrongPassword(t *testing.T) {
	w := New()

	if _, err := w.NewAccount("primary"); err != nil {
		t.Fatal(err)
	}

	encrypted, err := Encrypt(w, []byte(testWalletPassword))
	if err != nil {
		t.Fatal(err)
	}

	_, err = Decrypt(encrypted, []byte("wrong-password-2026"))
	if err == nil {
		t.Fatal("expected wrong password to fail")
	}
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	w := New()

	if _, err := w.NewAccount("primary"); err != nil {
		t.Fatal(err)
	}

	encrypted, err := Encrypt(w, []byte(testWalletPassword))
	if err != nil {
		t.Fatal(err)
	}

	var envelope encryptedWallet

	if err := json.Unmarshal(encrypted, &envelope); err != nil {
		t.Fatal(err)
	}

	envelope.Ciphertext[0] ^= 0xff

	tampered, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Decrypt(tampered, []byte(testWalletPassword))
	if err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}
}

func TestEncryptRejectsShortPassword(t *testing.T) {
	w := New()

	_, err := Encrypt(w, []byte("short"))
	if err == nil {
		t.Fatal("expected short password to fail")
	}
}

func TestDecryptRejectsShortPassword(t *testing.T) {
	_, err := Decrypt([]byte("{}"), []byte("short"))
	if err == nil {
		t.Fatal("expected short password to fail")
	}
}

// TestSaveEncryptedAndLoadEncrypted menguji penyimpanan
// dan pembacaan wallet terenkripsi.
func TestSaveEncryptedAndLoadEncrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wallet.encrypted.json")

	w := New()

	account, err := w.NewAccount("primary")
	if err != nil {
		t.Fatal(err)
	}

	err = SaveEncrypted(path, w, []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("SaveEncrypted failed: %v", err)
	}

	// Pastikan file berhasil dibuat.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("wallet file not found: %v", err)
	}

	if info.Size() == 0 {
		t.Fatal("encrypted wallet file is empty")
	}

	// Pastikan private key tidak tersimpan plaintext.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if contains(data, []byte(account.Private)) {
		t.Fatal("private key appears in encrypted file")
	}

	// Baca wallet menggunakan password yang benar.
	loaded, err := LoadEncrypted(path, []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("LoadEncrypted failed: %v", err)
	}

	if len(loaded.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(loaded.Accounts))
	}

	if loaded.Accounts[0].Address != account.Address {
		t.Fatal("address changed after saving")
	}

	if loaded.Accounts[0].Private != account.Private {
		t.Fatal("private key changed after saving")
	}
}

// TestLoadEncryptedRejectsWrongPassword memastikan
// password yang salah tidak dapat membuka wallet.
func TestLoadEncryptedRejectsWrongPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.encrypted.json")

	w := New()

	if _, err := w.NewAccount("primary"); err != nil {
		t.Fatal(err)
	}

	if err := SaveEncrypted(path, w, []byte(testWalletPassword)); err != nil {
		t.Fatal(err)
	}

	_, err := LoadEncrypted(path, []byte("wrong-password-2026"))
	if err == nil {
		t.Fatal("expected wrong password to fail")
	}
}

// TestLoadEncryptedRejectsCorruptedFile memastikan
// file wallet yang rusak ditolak.
func TestLoadEncryptedRejectsCorruptedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.encrypted.json")

	if err := os.WriteFile(path, []byte("invalid-json"), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := LoadEncrypted(path, []byte(testWalletPassword))
	if err == nil {
		t.Fatal("expected corrupted wallet to fail")
	}
}

// TestSaveEncryptedDoesNotOverwrite memastikan
// file tujuan yang sudah ada tidak ditimpa.
func TestSaveEncryptedDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.encrypted.json")

	original := []byte("original-wallet-data")

	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}

	w := New()

	if _, err := w.NewAccount("primary"); err != nil {
		t.Fatal(err)
	}

	err := SaveEncrypted(path, w, []byte(testWalletPassword))
	if err == nil {
		t.Fatal("expected existing wallet file to be protected")
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(after) != string(original) {
		t.Fatal("existing wallet file was overwritten")
	}
}

// TestSaveEncryptedRejectsNilWallet memastikan
// wallet nil tidak dapat disimpan.
func TestSaveEncryptedRejectsNilWallet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.encrypted.json")

	err := SaveEncrypted(path, nil, []byte(testWalletPassword))
	if err == nil {
		t.Fatal("expected nil wallet to fail")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wallet file should not have been created")
	}
}

func contains(data, value []byte) bool {
	if len(value) == 0 || len(value) > len(data) {
		return false
	}

	for i := 0; i <= len(data)-len(value); i++ {
		match := true

		for j := range value {
			if data[i+j] != value[j] {
				match = false
				break
			}
		}

		if match {
			return true
		}
	}

	return false
}


func TestSaveEncryptedReplacePreservesPreviousEncryptedWallet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.encrypted.json")
	w := New()
	first, err := w.NewAccount("primary")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveEncrypted(path, w, []byte(testWalletPassword)); err != nil {
		t.Fatal(err)
	}

	second, err := w.NewAccount("secondary")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveEncryptedReplace(path, w, []byte(testWalletPassword)); err != nil {
		t.Fatalf("SaveEncryptedReplace failed: %v", err)
	}

	current, err := LoadEncrypted(path, []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("load updated wallet: %v", err)
	}
	if len(current.Accounts) != 2 {
		t.Fatalf("expected 2 current accounts, got %d", len(current.Accounts))
	}
	if current.Accounts[0].Address != first.Address || current.Accounts[1].Address != second.Address {
		t.Fatal("updated wallet accounts do not match")
	}

	backups, err := filepath.Glob(path + ".bak-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("expected one preserved backup, got %d", len(backups))
	}
	previous, err := LoadEncrypted(backups[0], []byte(testWalletPassword))
	if err != nil {
		t.Fatalf("previous encrypted backup cannot be opened: %v", err)
	}
	if len(previous.Accounts) != 1 || previous.Accounts[0].Address != first.Address {
		t.Fatal("backup does not contain the previous wallet state")
	}
}
