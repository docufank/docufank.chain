# docufank MetaMask Snap

This package adds a **separate MetaMask-derived Ed25519 account** for the docufank UTXO network. It is deliberately independent from the native docufank wallet.

## Security and compatibility boundaries

- The native docufank primary wallet, its encrypted wallet file, private keys, and founder address are not read, imported, modified, or replaced.
- The Snap derives its own deterministic 32-byte seed from MetaMask's Snap-specific entropy API, using the salt `docufank:metamask-secondary-wallet:v1`.
- The Snap never returns or logs private key material.
- The address algorithm mirrors `internal/wallet.AddressFromPublic`: SHA-256 over the lowercase hexadecimal Ed25519 public-key string, prefixed with `df1` and truncated to 40 hexadecimal characters.
- Message signatures use Ed25519 over the UTF-8 message bytes, matching `internal/crypto.Sign`.
- Every message signature requires an explicit MetaMask confirmation dialog.
- This is a custom Snap JSON-RPC integration, not an EVM chain. It does not add an Ethereum network, create an ERC-20 token, or make DOCU visible as an ETH asset.
- The first development milestone supports account discovery and message signing only. DOCU balance lookup and transaction submission remain disabled until a production node API exposes safe UTXO queries, transaction construction, fee selection, signature verification, and broadcast.
- The Snap currently does not appear as a native MetaMask account tile. MetaMask's Keyring API is designed for custom EVM accounts, and MetaMask's current documentation says it is not accepting allowlisting requests for Custom EVM Account Snaps.

## Derivation

The Snap uses `snap_getEntropy` with a Snap-specific salt. This produces deterministic entropy isolated to this Snap and MetaMask account; it does not expose the MetaMask Secret Recovery Phrase. The resulting 32-byte value is used as an Ed25519 seed.

The path/salt is versioned. Do not change it casually: changing the salt creates a different DOCU address. A future address migration must be explicit and tested.

## Local development

Prerequisites:

- Node.js and npm (the repository's Go runtime is unaffected).
- MetaMask Flask 12 or later for local Snap development and JSX-based Snap dialogs.
- A modern browser with MetaMask Flask installed.

Build the Snap:

```powershell
cd integrations/metamask-snap
npm install
npm run build
npm run serve
```

Run the companion dapp in a second terminal:

```powershell
cd integrations/metamask-snap/dapp
npm install
npm run dev
```

Open the Vite URL shown by the terminal (normally `http://127.0.0.1:5173`). Select **Connect MetaMask Snap**, review the requested permissions, and approve. The companion dapp requests the local Snap at `local:http://localhost:8081`.

After connecting, the dapp displays the separate DOCU address and public key. Enter a message and select **Review and sign message**. MetaMask displays a confirmation dialog; the signature is returned only after approval.

## RPC methods

The companion dapp calls these custom methods through `wallet_invokeSnap`:

| Method | Purpose |
|---|---|
| `docufank_getCapabilities` | Reports supported features and explicit unsupported operations. |
| `docufank_getAccount` | Returns the secondary account address, public key, and network label. |
| `docufank_signMessage` | Requests explicit user confirmation, then returns an Ed25519 message signature. |

## Production checklist

Before publishing or using this Snap with real DOCU value:

1. Add cross-language test vectors proving that the Snap's public key, address, and Ed25519 signatures match the Go implementation.
2. Add a reviewed transaction signing format with domain separation and replay-protection fields.
3. Integrate a production HTTPS node API with strict origin controls, TLS, rate limits, and verified chain responses.
4. Implement UTXO selection, change outputs, fees, transaction serialization, signature verification, and broadcast.
5. Add automated tests, Snapper security scanning, dependency review, and an independent security audit.
6. Publish the package to npm and update the manifest checksum and installation instructions.
7. Do not claim official MetaMask account-tile support unless MetaMask's Keyring API eligibility requirements are met.

## References

- [MetaMask Snaps overview](https://docs.metamask.com/snaps/learn/about-snaps/)
- [MetaMask Snap entropy API](https://docs.metamask.com/snaps/reference/snaps-api/snap_getentropy/)
- [MetaMask custom JSON-RPC APIs](https://docs.metamask.com/snaps/learn/about-snaps/apis/)
- [MetaMask connect to a Snap](https://docs.metamask.com/snaps/how-to/connect-to-a-snap/)
- [MetaMask Custom EVM Accounts](https://docs.metamask.com/snaps/features/custom-evm-accounts/)
