# Founder Wallet Operational Security

This runbook defines the minimum operational controls for any founder wallet used with docufank.chain.

## Non-negotiable rules

- Never commit wallet files, encrypted wallet files, private keys, seed phrases, recovery material, or wallet passwords.
- Never upload wallet material to GitHub Issues, Pull Requests, Actions artifacts, CI variables, chat, cloud drives, or source archives.
- The public founder address is not a secret. Its private key is.
- Do not use a founder wallet on a machine suspected of malware infection.
- Do not treat encryption at rest as protection against malware running in the user's session.

## Recommended storage model

1. Keep the founder signing key offline whenever it is not needed.
2. Use a dedicated, patched device for founder signing. Do not use it for browsing, email attachments, gaming, or untrusted downloads.
3. Keep an encrypted backup on separate offline media, stored separately from the primary device.
4. Use a unique high-entropy wallet password. Never save it in the repository, scripts, terminal command history, or the same location as the wallet file.
5. Verify backups periodically on a trusted offline device. Never paste wallet contents or passwords into support requests.
6. Keep ordinary miner wallets separate from the founder wallet.

## Windows workstation baseline

On a supported Windows installation:

- Keep Windows Security intelligence and Windows updates current.
- Enable Microsoft Defender real-time protection and Tamper Protection.
- Enable Controlled Folder Access where compatible with the workload.
- Use a standard (non-administrator) account for daily work.
- Keep Windows Firewall enabled.
- Do not run unknown binaries or PowerShell scripts copied from chat, email, or issue comments.
- Run a full scan. If compromise is suspected, disconnect the machine from networks and use Microsoft Defender Offline scan or rebuild from trusted installation media.

Names and availability of Windows Security settings may vary by Windows version and edition.

## GitHub and source-control controls

- Keep wallet and key material outside the repository.
- Review staged files before every commit.
- Require secret scanning on pushes and pull requests.
- Treat a secret-scanner finding as a security incident; removing the file in a later commit does not erase it from Git history.
- If a private key was ever committed or exposed, assume it is compromised. Remove it from history where appropriate, rotate the key, and do not reuse it.

## Malware or suspected key exposure response

1. Stop using the affected machine for wallet operations.
2. Disconnect it from networks if active compromise is suspected.
3. Do not enter the wallet password again on that machine.
4. From a known-clean device, create a new wallet/key pair using a trusted process.
5. If the compromised key controls assets, move them to a new address only after the new signing environment is trusted and the transaction path is independently verified.
6. Revoke exposed tokens and credentials, and investigate how the compromise occurred.
7. Preserve logs and evidence without copying private wallet material into tickets or chat.

## Current implementation limitations

The repository's encrypted wallet uses authenticated encryption for data at rest. This does not protect a key after the wallet is decrypted in process memory, from keyloggers, screen capture, clipboard theft, malicious binaries, a compromised operating system, or a privileged attacker.

Hardware-wallet signing and a formally reviewed offline-signing workflow must not be advertised as supported until they are implemented and independently tested.

This runbook is operational guidance, not a security audit or a guarantee that the software is malware-proof.


## Encrypted wallet CLI behavior

The CLI uses `wallet.encrypted.json` as its only wallet source for normal operations.

- `docufank wallet new [label]` creates an encrypted wallet on first use. If one already exists, it unlocks it before adding an account.
- `docufank wallet import <label>` prompts for the private key without echoing it. Passing a private key as a command-line argument is rejected.
- `docufank wallet list`, `show`, and `scan` unlock the encrypted wallet.
- `docufank tx ...` and `docufank add <file> --sign` unlock the encrypted wallet before signing.
- `docufank wallet migrate-legacy` (also available as `wallet encrypt`) explicitly migrates an existing `wallet.json` into a new encrypted file. It does not delete the legacy file.
- `docufank wallet verify-encrypted [address]` validates the encrypted wallet without printing private keys.
- `docufank wallet export` is disabled because printing private keys to a terminal can leak them into scrollback, recordings, or logs.

If an encrypted wallet exists but cannot be unlocked, the CLI fails closed. It never falls back to `wallet.json`. If only a legacy plaintext wallet exists, migrate it explicitly before normal wallet operations. Keep the legacy file protected until the encrypted copy has been verified and a separate recovery backup has been checked.

The CLI drops references to decrypted private-key strings after operations, but Go strings and runtime memory cannot be reliably zeroized. This reduces accidental retention; it is not protection against malware, memory inspection, debuggers, or a compromised operating system.


## V2 offline signing roadmap

The V2 offline-signing architecture is documented in [V2 Offline Transaction Signing Design](V2_OFFLINE_SIGNING_DESIGN.md). It is a design document, not an implemented feature. In particular, the current V2 signature preimage does not bind the network identifier or previous-output amount/owner metadata. An offline signer must authenticate previous outputs independently before it can safely approve a transaction. Do not use an ad-hoc unsigned JSON file as a signing request, and do not describe the current CLI as supporting offline V2 signing.
