# docufank.chain

**An Open-Source Blockchain Implementation Built with Go (Golang).**

docufank.chain is an independently developed educational blockchain implementation designed to explore and implement core blockchain architecture, including Proof of Work consensus, transaction processing, state management, wallet systems, cryptographic security, JSON-RPC APIs, and peer-to-peer (P2P) networking.

The project also provides document authenticity verification through cryptographic document hashing and digital signatures.

## Features

### 1. Blockchain Core
- Block structure and blockchain data model.
- SHA-256 block hashing.
- Previous block hash linking.
- Blockchain integrity validation.

### 2. Consensus Mechanism
- Proof of Work (PoW).
- Configurable mining difficulty.
- Block mining and validation.

### 3. Transaction & State Management
- Transaction data model.
- Blockchain state management.
- Transaction processing.
- Genesis balance allocation.

### 4. Mempool & Mining
- Pending transaction management.
- Mempool implementation.
- Transaction inclusion in mined blocks.
- Block mining process.

### 5. Wallet System
- Wallet address generation.
- Account management.
- Wallet import and export.
- Cryptographic key management.

### 6. Cryptography
- SHA-256 cryptographic hashing.
- Ed25519 digital signatures.
- Public and private key generation.
- Transaction and document signature support.

### 7. Document Authenticity Verification
- Document hash registration.
- Document existence verification.
- Timestamp-based document records.
- Digital signature verification.
- Duplicate document rejection.

### 8. P2P Networking
- Peer-to-peer blockchain node communication.
- P2P networking implementation.

### 9. JSON-RPC API
- JSON-RPC interface.
- Blockchain interaction through the server service.
- RPC-based access to blockchain functionality.

### 10. Data Persistence
- Local JSON-based blockchain storage.
- Blockchain data persistence (`chain.json`).
- Cryptographic key persistence (`keypair.json`).

## Technology Stack

| Technology | Purpose |
|---|---|
| Go (Golang) | Core implementation |
| SHA-256 | Cryptographic hashing |
| Ed25519 | Digital signatures |
| Proof of Work | Consensus mechanism |
| JSON | Data persistence |
| JSON-RPC | Blockchain API |
| P2P Networking | Node communication |
| Git & GitHub | Version control and collaboration |

## Requirements

- Go 1.21 or later.

## Getting Started

Clone the repository:

```bash
git clone https://github.com/docufank/docufank.chain.git
cd docufank.chain
```

## Usage

Run the following commands from the project root directory.

### Generate Cryptographic Keys

```bash
go run ./cmd/docufank keygen
```

### Register a Document

```bash
go run ./cmd/docufank add <file>
```

### Register a Document with Digital Signature

```bash
go run ./cmd/docufank add <file> --sign
```

### Verify a Document

```bash
go run ./cmd/docufank verify <file>
```

### List and Validate Blockchain

```bash
go run ./cmd/docufank list
```

## Run a V2 P2P Node with Docker

Docker image distribution through GitHub Container Registry (GHCR), including mutual TLS setup and persistent database instructions, is documented in [`deploy/docker/README.md`](deploy/docker/README.md). The public image is published for Linux AMD64 and ARM64 after a versioned release tag is pushed and its CI checks pass.

## Project Goals

The main goals of docufank.chain are:

- Explore blockchain architecture and implementation using Go.
- Understand Proof of Work consensus and mining mechanisms.
- Implement transaction processing and blockchain state management.
- Explore wallet architecture and cryptographic key management.
- Implement peer-to-peer blockchain communication.
- Provide blockchain interaction through JSON-RPC.
- Apply cryptographic techniques to document authenticity verification.

## Project Type

**Solo Project | Open Source | Educational Blockchain Implementation**

## License

MIT License.

## Repository

https://github.com/docufank/docufank.chain