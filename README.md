# docufank

Open source educational blockchain for document authenticity verification.
Records document hashes on-chain and verifies existence and timestamp.

## Features

- SHA-256 block hashing
- Document hash recording (`add`)
- Document verification (`verify`)
- Chain listing and validation (`list`)
- Local JSON persistence (`chain.json`)

## Requirements

- Go 1.21+

## Usage

Jalankan perintah berikut dari root proyek:

```bash
go run ./cmd/docufank list
go run ./cmd/docufank add <file>
go run ./cmd/docufank verify <file>
