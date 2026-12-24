package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"golang.org/x/term"
)

// readPassword membaca password tanpa menampilkannya di terminal.
func readPassword(prompt string) ([]byte, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("password harus dimasukkan melalui terminal interaktif")
	}

	fmt.Print(prompt)

	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()

	if err != nil {
		return nil, fmt.Errorf("gagal membaca password: %w", err)
	}

	return password, nil
}

// promptNewPassword meminta password baru dan konfirmasi.
func promptNewPassword() ([]byte, error) {
	password, err := readPassword("Buat password wallet: ")
	if err != nil {
		return nil, err
	}

	if len(password) < 12 {
		clearPassword(password)
		return nil, errors.New("password minimal 12 karakter")
	}

	confirmation, err := readPassword("Ulangi password wallet: ")
	if err != nil {
		clearPassword(password)
		return nil, err
	}

	if !bytes.Equal(password, confirmation) {
		clearPassword(password)
		clearPassword(confirmation)
		return nil, errors.New("konfirmasi password tidak cocok")
	}

	clearPassword(confirmation)
	return password, nil
}

// clearPassword membersihkan isi buffer password.
func clearPassword(password []byte) {
	for i := range password {
		password[i] = 0
	}
}
