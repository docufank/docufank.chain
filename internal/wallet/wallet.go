package wallet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/docufank/docufank.chain/internal/crypto"
)

type Account struct {
	Label   string `json:"label"`
	Address string `json:"address"`
	Public  string `json:"public"`
	Private string `json:"private"`
}

type Wallet struct {
	Accounts []Account `json:"accounts"`
}

func New() *Wallet {
	return &Wallet{
		Accounts: []Account{},
	}
}

// Load membaca wallet lama dalam format JSON plaintext.
// Fungsi ini dipertahankan untuk kompatibilitas wallet lama.
func Load(path string) (*Wallet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var w Wallet

	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("decode wallet: %w", err)
	}

	return &w, nil
}

// Save menyimpan wallet dalam format JSON plaintext.
// Hanya gunakan untuk kompatibilitas atau backup legacy.
func Save(path string, w *Wallet) error {
	if w == nil {
		return fmt.Errorf("wallet is nil")
	}

	data, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal wallet: %w", err)
	}

	return os.WriteFile(path, data, 0600)
}

// SaveEncrypted menyimpan wallet dalam format terenkripsi.
//
// File ditulis ke file sementara terlebih dahulu.
// File tujuan yang sudah ada tidak akan ditimpa.
func SaveEncrypted(path string, w *Wallet, password []byte) error {
	if path == "" {
		return fmt.Errorf("wallet path is empty")
	}

	if w == nil {
		return fmt.Errorf("wallet is nil")
	}

	// Enkripsi wallet sebelum menyentuh file tujuan.
	data, err := Encrypt(w, password)
	if err != nil {
		return fmt.Errorf("encrypt wallet: %w", err)
	}

	dir := filepath.Dir(path)
	base := filepath.Base(path)

	// Buat file sementara di direktori yang sama.
	tempFile, err := os.CreateTemp(
		dir,
		"."+base+".tmp-*",
	)
	if err != nil {
		return fmt.Errorf("create temporary wallet file: %w", err)
	}

	tempPath := tempFile.Name()

	// Bersihkan file sementara jika proses gagal.
	defer os.Remove(tempPath)

	// Atur permission file.
	if err := tempFile.Chmod(0600); err != nil {
		tempFile.Close()
		return fmt.Errorf("set wallet file permission: %w", err)
	}

	// Tulis data terenkripsi.
	if _, err := tempFile.Write(data); err != nil {
		tempFile.Close()
		return fmt.Errorf("write encrypted wallet: %w", err)
	}

	// Pastikan data dikirim ke sistem penyimpanan.
	if err := tempFile.Sync(); err != nil {
		tempFile.Close()
		return fmt.Errorf("sync encrypted wallet: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary wallet file: %w", err)
	}

	// Jangan menimpa wallet terenkripsi yang sudah ada.
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("wallet file already exists: %s", path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("check wallet destination: %w", err)
	}

	// Pindahkan file sementara ke lokasi tujuan.
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("save encrypted wallet: %w", err)
	}

	return nil
}

// LoadEncrypted membaca dan mendekripsi wallet.
func LoadEncrypted(path string, password []byte) (*Wallet, error) {
	if path == "" {
		return nil, fmt.Errorf("wallet path is empty")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read encrypted wallet: %w", err)
	}

	w, err := Decrypt(data, password)
	if err != nil {
		return nil, fmt.Errorf("load encrypted wallet: %w", err)
	}

	return w, nil
}

func (w *Wallet) NewAccount(label string) (Account, error) {
	if w == nil {
		return Account{}, fmt.Errorf("wallet is nil")
	}

	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		return Account{}, err
	}

	acc := Account{
		Label:   label,
		Address: AddressFromPublic(kp.Public),
		Public:  kp.Public,
		Private: kp.Private,
	}

	w.Accounts = append(w.Accounts, acc)

	return acc, nil
}

func (w *Wallet) Import(label, privateHex string) (Account, error) {
	return w.ImportBytes(label, []byte(privateHex))
}

// ImportBytes imports a private key from a mutable byte buffer.
func (w *Wallet) ImportBytes(label string, privateHex []byte) (Account, error) {
	if w == nil {
		return Account{}, fmt.Errorf("wallet is nil")
	}

	kp, err := crypto.KeyPairFromPrivateBytes(privateHex)
	if err != nil {
		return Account{}, err
	}

	addr := AddressFromPublic(kp.Public)
	for _, a := range w.Accounts {
		if a.Address == addr {
			return Account{}, fmt.Errorf("account already exists: %s", addr)
		}
	}

	acc := Account{
		Label:   label,
		Address: addr,
		Public:  kp.Public,
		Private: kp.Private,
	}
	w.Accounts = append(w.Accounts, acc)
	return acc, nil
}

func (w *Wallet) ByAddress(addr string) (Account, bool) {
	if w == nil {
		return Account{}, false
	}

	for _, a := range w.Accounts {
		if a.Address == addr {
			return a, true
		}
	}

	return Account{}, false
}

func (w *Wallet) ByPublic(pub string) (Account, bool) {
	if w == nil {
		return Account{}, false
	}

	for _, a := range w.Accounts {
		if a.Public == pub {
			return a, true
		}
	}

	return Account{}, false
}

// SaveEncryptedReplace memperbarui wallet terenkripsi.
// Wallet lama dipindahkan ke file backup sebelum file baru dipasang.
// Jika pemasangan gagal, fungsi mencoba memulihkan wallet lama.
func SaveEncryptedReplace(path string, w *Wallet, password []byte) error {
	if path == "" {
		return fmt.Errorf("wallet path is empty")
	}

	if w == nil {
		return fmt.Errorf("wallet is nil")
	}

	// Enkripsi sebelum mengubah file apa pun.
	data, err := Encrypt(w, password)
	if err != nil {
		return fmt.Errorf("encrypt wallet: %w", err)
	}

	// Pastikan wallet tujuan tersedia dan merupakan file biasa.
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect existing wallet: %w", err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("wallet destination is not a regular file")
	}

	backupPath := path + ".bak-" + time.Now().UTC().Format("20060102T150405.000000000")
	if _, err := os.Lstat(backupPath); err == nil {
		return fmt.Errorf("wallet backup already exists: %s", backupPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect wallet backup: %w", err)
	}

	dir := filepath.Dir(path)
	base := filepath.Base(path)

	tempFile, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary wallet: %w", err)
	}

	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	if err := tempFile.Chmod(0600); err != nil {
		tempFile.Close()
		return fmt.Errorf("set temporary wallet permission: %w", err)
	}

	if _, err := tempFile.Write(data); err != nil {
		tempFile.Close()
		return fmt.Errorf("write temporary wallet: %w", err)
	}

	if err := tempFile.Sync(); err != nil {
		tempFile.Close()
		return fmt.Errorf("sync temporary wallet: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary wallet: %w", err)
	}

	// Pindahkan wallet lama ke backup.
	if err := os.Rename(path, backupPath); err != nil {
		return fmt.Errorf("backup existing wallet: %w", err)
	}

	// Pasang wallet baru.
	if err := os.Rename(tempPath, path); err != nil {
		// Coba pulihkan wallet lama.
		if restoreErr := os.Rename(backupPath, path); restoreErr != nil {
			return fmt.Errorf(
				"install new wallet failed: %v; restore backup failed: %w",
				err,
				restoreErr,
			)
		}

		return fmt.Errorf("install new wallet: %w", err)
	}

	return nil
}
