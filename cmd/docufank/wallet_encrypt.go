package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/docufank/docufank.chain/internal/wallet"
)

const encryptedWalletFile = "wallet.encrypted.json"

func encryptLegacyWallet() {
	// Pastikan wallet lama adalah file biasa, bukan symbolic link.
	legacyInfo, err := os.Lstat(walletFile)
	if err != nil {
		fmt.Println("Error: wallet lama tidak ditemukan:", err)
		return
	}
	if !legacyInfo.Mode().IsRegular() {
		fmt.Println("Error: wallet lama bukan file biasa; migrasi dibatalkan.")
		return
	}

	// Jangan pernah menimpa wallet terenkripsi yang sudah ada.
	encryptedInfo, err := os.Lstat(encryptedWalletFile)
	if err == nil {
		fmt.Println("Error: wallet terenkripsi sudah ada.")
		fmt.Println("File tidak diubah.")
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Println("Error memeriksa wallet terenkripsi:", err)
		return
	}
	_ = encryptedInfo

	// Baca wallet lama.
	w, err := wallet.Load(walletFile)
	if err != nil {
		fmt.Println("Error membaca wallet lama:", err)
		return
	}

	defer clearWalletPrivateKeys(w)

	if len(w.Accounts) == 0 {
		fmt.Println("Error: wallet tidak memiliki akun.")
		return
	}

	// Minta password baru.
	password, err := promptNewPassword()
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	defer clearPassword(password)

	// Simpan sebagai wallet terenkripsi.
	if err := wallet.SaveEncrypted(encryptedWalletFile, w, password); err != nil {
		fmt.Println("Error mengenkripsi wallet:", err)
		fmt.Println("Wallet lama tetap tidak berubah.")
		return
	}

	// Verifikasi hasil enkripsi dengan membukanya kembali.
	verified, err := wallet.LoadEncrypted(encryptedWalletFile, password)
	if err != nil {
		fmt.Println("Error verifikasi wallet terenkripsi:", err)
		fmt.Println("Jangan hapus wallet lama.")
		return
	}

	defer clearWalletPrivateKeys(verified)

	if len(verified.Accounts) != len(w.Accounts) {
		fmt.Println("Error: jumlah akun hasil verifikasi tidak cocok.")
		fmt.Println("Jangan hapus wallet lama.")
		return
	}

	for i, account := range w.Accounts {
		if verified.Accounts[i].Address != account.Address ||
			verified.Accounts[i].Public != account.Public ||
			verified.Accounts[i].Private != account.Private {
			fmt.Println("Error: data akun hasil verifikasi tidak cocok.")
			fmt.Println("Jangan hapus wallet lama.")
			return
		}
	}

	fmt.Println()
	fmt.Println("Wallet berhasil dienkripsi dan diverifikasi.")
	fmt.Println("File baru:", encryptedWalletFile)
	fmt.Println("Wallet lama tetap tersimpan:", walletFile)
	fmt.Println("Jangan hapus wallet lama sebelum seluruh pengujian selesai.")
}

func verifyEncryptedWallet(args []string) {
	info, err := os.Lstat(encryptedWalletFile)
	if err != nil {
		fmt.Println("Wallet verification failed:", err)
		return
	}
	if !info.Mode().IsRegular() {
		fmt.Println("Wallet verification failed: encrypted wallet is not a regular file.")
		return
	}

	password, err := readPassword("Password wallet: ")
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	defer clearPassword(password)

	w, err := wallet.LoadEncrypted(encryptedWalletFile, password)
	if err != nil {
		fmt.Println("Wallet verification failed:", err)
		return
	}

	defer clearWalletPrivateKeys(w)

	fmt.Println()
	fmt.Println("DOCUFANK ENCRYPTED WALLET VERIFICATION")
	fmt.Println("======================================")
	fmt.Printf("File              : %s\n", encryptedWalletFile)
	fmt.Printf("Accounts verified : %d\n", len(w.Accounts))
	for _, account := range w.Accounts {
		fmt.Printf("Label             : %s\n", account.Label)
		fmt.Printf("Address           : %s\n", account.Address)
		fmt.Println("Private Key       : [HIDDEN]")
		fmt.Println("Key Integrity     : VALID")
	}

	if len(args) > 0 {
		found := false
		for _, account := range w.Accounts {
			if account.Address == args[0] {
				found = true
				fmt.Println("Target Address    : MATCH")
				break
			}
		}
		if !found {
			fmt.Println("Target Address    : NOT FOUND")
			return
		}
	}
	fmt.Println("RESULT            : ENCRYPTED WALLET VERIFIED")
}

// handleWalletCreateOrImport creates or updates the encrypted wallet.
// Private keys are read through a hidden terminal prompt, never argv.
func handleWalletCreateOrImport(args []string) {
	command := args[0]
	label := ""
	if len(args) > 1 {
		label = args[1]
	}
	if command == "import" && len(args) != 2 {
		fmt.Println("Usage: docufank wallet import <label>")
		fmt.Println("Private key must be entered through the hidden terminal prompt; command-line key arguments are rejected.")
		return
	}

	var w *wallet.Wallet
	var password []byte
	created := false

	info, statErr := os.Lstat(encryptedWalletFile)
	switch {
	case statErr == nil:
		if !info.Mode().IsRegular() {
			fmt.Println("Error: encrypted wallet path is not a regular file.")
			return
		}
		var err error
		password, err = readPassword("Password wallet: ")
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		w, err = wallet.LoadEncrypted(encryptedWalletFile, password)
		if err != nil {
			clearPassword(password)
			fmt.Println("Error membuka wallet terenkripsi:", err)
			fmt.Println("Tidak ada fallback ke wallet plaintext.")
			return
		}
	case !os.IsNotExist(statErr):
		fmt.Println("Error memeriksa wallet terenkripsi:", statErr)
		return
	default:
		if _, err := os.Lstat(walletFile); err == nil {
			fmt.Println("Error: ditemukan wallet plaintext lama.")
			fmt.Println("Jalankan 'docufank wallet migrate-legacy' terlebih dahulu.")
			fmt.Println("Wallet lama tidak dibaca atau diubah otomatis.")
			return
		} else if !os.IsNotExist(err) {
			fmt.Println("Error memeriksa wallet lama:", err)
			return
		}
		var err error
		password, err = promptNewPassword()
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		w = wallet.New()
		created = true
	}
	defer clearPassword(password)
	defer clearWalletPrivateKeys(w)

	var account wallet.Account
	var err error
	switch command {
	case "new":
		account, err = w.NewAccount(label)
	case "import":
		privateKey, readErr := readPassword("Private key hex (input tersembunyi): ")
		if readErr != nil {
			fmt.Println("Error membaca private key:", readErr)
			return
		}
		account, err = w.ImportBytes(label, privateKey)
		clearPassword(privateKey)
	default:
		fmt.Println("Unknown wallet command")
		return
	}
	if err != nil {
		fmt.Println("Error:", err)
		return
	}

	if created {
		err = wallet.SaveEncrypted(encryptedWalletFile, w, password)
	} else {
		err = wallet.SaveEncryptedReplace(encryptedWalletFile, w, password)
	}
	if err != nil {
		fmt.Println("Error menyimpan wallet terenkripsi:", err)
		fmt.Println("Jangan hapus atau mengubah file wallet secara manual.")
		return
	}

	fmt.Printf("Address: %s\n", account.Address)
	fmt.Printf("Public:  %s\n", account.Public)
	fmt.Println("Wallet tersimpan dalam format terenkripsi.")
	account.Private = ""
}

// clearWalletPrivateKeys drops references to private-key strings held by a
// decrypted wallet. Go strings cannot be reliably zeroized in memory.
func clearWalletPrivateKeys(w *wallet.Wallet) {
	if w == nil {
		return
	}
	for i := range w.Accounts {
		w.Accounts[i].Private = ""
	}
}
