# DOCUFANK address and mining interoperability

## Base58Check

The wallet package now provides a pure-Go Base58Check codec compatible with the format implemented by bitcoin/libbase58:

- payload format: one version byte, payload bytes, and the first four bytes of double SHA-256(version || payload).
- EncodeBase58Check and DecodeBase58Check expose the generic codec.
- EncodeAddressBase58 and DecodeAddressBase58 provide reversible display aliases for the existing 20-byte DOCU address hash.

The implementation is Go-native to keep Windows, Linux, and macOS builds free of CGO, libgcrypt, and C toolchain requirements. It follows the documented libbase58 Base58Check wire format rather than linking the archived C project.

### Address compatibility policy

The current canonical DOCU address remains df1 followed by 40 hexadecimal characters. Existing wallet files, transaction outputs, Genesis allocations, and V2 chain data continue to use that canonical representation.

No default Base58 version byte is assigned in this change. Callers must pass the version explicitly. A network-wide version byte must be selected and documented before Base58 strings are accepted as canonical transaction addresses. This avoids silently changing address identity or introducing a cross-network address collision.

## libblkmaker assessment

bitcoin/libblkmaker is a C implementation of Bitcoin getblocktemplate (GBT/BIP-22/BIP-23). It builds work using Bitcoin's block-template and 80-byte header conventions.

DOCUFANK V2 does not use Bitcoin's header format. BlockV2 serializes version, height, timestamp, previous hash, Merkle root, a 64-bit nonce, and a one-byte leading-zero difficulty field, then applies DOCUFANK's own double-SHA256 proof-of-work rule. Bitcoin GBT miners and libblkmaker therefore cannot construct a consensus-valid DOCUFANK V2 block merely by pointing them at a JSON-RPC endpoint.

Directly linking the archived C library would add CGO and C-library build dependencies without solving the consensus-format mismatch. It is intentionally not linked into the node in this change.

### Safe integration path

To support external mining hardware/software, DOCUFANK needs a DOCU-native work-template and submit-work API. That adapter must:

1. expose the exact DOCUFANK V2 header fields and serialization, not claim Bitcoin 80-byte header compatibility;
2. include a coinbase payout for the submitting miner and preserve the V2 subsidy/fee rules;
3. validate nonce, hash, Merkle root, previous tip, expected difficulty, and full block consensus on submission;
4. reject stale templates and never accept a miner-supplied reward amount;
5. relay only fully accepted blocks through the existing authenticated P2P network.

A dedicated libblkmaker fork would only make sense if it is modified to implement DOCUFANK's header, nonce, and proof-of-work rules. That is a separate miner project and must be tested against the Go consensus implementation before use.

## Multi-node validation

The P2P test suite includes local multi-node tests for seed reconnect, peer gossip, chain synchronization/reorganization, transaction relay, block relay, and mutual TLS. A three-node mutual-TLS discovery test is added alongside the Base58 tests.

Local loopback tests do not replace independent testing across real networks, NATs, and separately issued peer certificates. Public-network readiness still requires that operational validation.