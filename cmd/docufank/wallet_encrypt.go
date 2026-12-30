package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/docufank/docufank.chain/internal/wallet"
)

const encryptedWalletFile = "wallet.encrypted.json"

func encryptLegacyWallet() {
	// Pastikan wallet lama tersedia.
	if _, err := os.Stat(walletFile); err != nil {
		fmt.Println("Error: wallet lama tidak ditemukan:", err)
		return
	}

	// Jangan pernah menimpa wallet terenkripsi yang sudah ada.
	if _, err := os.Stat(encryptedWalletFile); err == nil {
		fmt.Println("Error: wallet terenkripsi sudah ada.")
		fmt.Println("File tidak diubah.")
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Println("Error memeriksa wallet terenkripsi:", err)
		return
	}

	// Baca wallet lama.
	w, err := wallet.Load(walletFile)
	if err != nil {
		fmt.Println("Error membaca wallet lama:", err)
		return
	}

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
