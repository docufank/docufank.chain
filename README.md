# docufank

Open source educational blockchain for document authenticity verification.
Records document hashes on-chain, verifies existence and timestamp, and
supports Ed25519 digital signatures to prove who recorded a document.

## Features

- SHA-256 block hashing
- Document hash recording (`add`)
- Document verification (`verify`)
- Chain listing and validation (`list`)
- Ed25519 digital signatures (`keygen`, `add --sign`)
- Duplicate document rejection
- Local JSON persistence (`chain.json`, `keypair.json`)

## Requirements

- Go 1.21+

## Usage

Jalankan perintah berikut dari root proyek:

```bash
go run ./cmd/docufank keygen
go run ./cmd/docufank add <file>
go run ./cmd/docufank add <file> --sign
go run ./cmd/docufank verify <file>
go run ./cmd/docufank list
