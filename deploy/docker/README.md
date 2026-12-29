# docufank V2 node with Docker

This deployment uses the public GitHub Container Registry (GHCR) image:

`ghcr.io/docufank/docufank-node`

The image contains the existing docufank UTXO V2 CLI. It does not create a new
Genesis automatically. A node must be initialized explicitly, and its database
must be kept in a persistent volume.

## Cost

GitHub currently states that Container registry image storage and bandwidth
are free. Keep the package **Public** so anyone can pull it without a GitHub
account. GitHub may change this policy in the future and says it will provide
at least one month's notice.

This avoids paying for a VPS or a private container registry. It does not mean
that compute, electricity, or internet access on each node operator's machine
is free. GitHub Actions usage and other GitHub services are also subject to
their own terms and limits.

## Pull the image

After the first successful tagged release:

```sh
docker pull ghcr.io/docufank/docufank-node:latest
```

Version-pinned example:

```sh
docker pull ghcr.io/docufank/docufank-node:1.0.0
```

The published image supports Linux AMD64 and ARM64.

## Initialize a node database once

Create a persistent directory on the host, ensure it is writable by the
container's unprivileged UID (65532), then initialize the V2 database:

```sh
mkdir -p "$PWD/docufank-data"
sudo chown -R 65532:65532 "$PWD/docufank-data"
docker run --rm \
  -v "$PWD/docufank-data:/data" \
  ghcr.io/docufank/docufank-node:latest \
  init-v2 /data/chain-v2.json
```

Initialization is deliberately separate: containers must not silently create
or replace chain state when they start. The program refuses to initialize over
an existing database. Back up the database before manual maintenance.

## Safe local-only mode

The image's default command binds to loopback inside the container:

```sh
docufank serve-v2 127.0.0.1:18334 "" /data/chain-v2.json
```

This is intentionally local-only. It does not expose a public P2P listener.
The V2 transport rejects plaintext P2P listeners on non-loopback addresses.
Do not change the bind address to `0.0.0.0` unless mutual TLS is configured.

## Join the real P2P network with mutual TLS

Before opening a public P2P listener, obtain a node certificate and private
key signed by the network CA, the CA certificate, and a peer fingerprint
allowlist from the network operator. The certificate must contain the DNS
name or IP address that other peers use to connect to this node. The allowlist
contains SHA-256 fingerprints of the peer leaf certificates, one per line.

Keep all certificates and private keys on the host. Do not bake them into the
image, commit them to Git, or send private keys to other node operators.

Example directory layout:

```text
node-config/
  node.crt
  node.key
  network-ca.crt
  allowed-peers.txt
  revoked-peers.txt   # optional
```

Run a network node (replace the seed address with a real, trusted peer):

```sh
docker run -d \
  --name docufank-node \
  --restart unless-stopped \
  -p 18334:18334/tcp \
  -v "$PWD/docufank-data:/data" \
  -v "$PWD/node-config:/certs:ro" \
  ghcr.io/docufank/docufank-node:latest \
  serve-v2 0.0.0.0:18334 "seed.example.org:18334" /data/chain-v2.json \
  --tls-cert /certs/node.crt \
  --tls-key /certs/node.key \
  --tls-ca /certs/network-ca.crt \
  --tls-allowlist /certs/allowed-peers.txt
```

Add `--tls-revoked /certs/revoked-peers.txt` after the allowlist when using
a revocation file. The revocation list takes precedence over the allowlist.
The peer policy applies to new TLS handshakes; existing connections must be
recycled after revocation changes.

The node certificate's SAN must match the host used in the seed address.
Configure firewall rules to allow inbound TCP 18334 only when you intend to
operate a publicly reachable peer. A node behind NAT/CGNAT may make outbound
connections but may not accept inbound connections.

## Docker Compose

A ready-to-edit TLS-enabled example is provided in
[`compose.yaml`](./compose.yaml). Set `DOCUFANK_SEEDS` to a comma-separated
list of trusted seed endpoints before starting it. Initialize the database
first using the one-time command above.

## Publishing and package visibility

The repository workflow builds and tests the source before publishing a
multi-architecture image when a version tag (`v*`) is pushed. It uses the
repository-scoped `GITHUB_TOKEN`; no personal access token or paid registry
account is required for CI publishing.

On the first publish, GitHub may create the package with **Private** visibility.
Open the package at
https://github.com/docufank/docufank.chain/pkgs/container/docufank-node,
go to **Package settings**, and change visibility to **Public**. Verify that
anonymous users can pull the image before announcing a release.

For a stable tag such as `v1.0.0`, the workflow publishes `1.0.0`,
`1.0`, and `latest`. A prerelease tag such as `v1.0.0-rc.1` does not
move `latest`.

## Important network and consensus notes

- This image runs V2 only; it does not introduce or migrate to V3.
- It does not change Genesis, consensus, supply, rewards, founder allocation,
  wallets, or existing chain data.
- Every operator must use the same V2 network and verified chain rules.
- The database is persistent host data, not part of the container image.
- This image does not include a public bootnode or guarantee peer discovery.
  The community still needs reachable, trusted seed nodes.
- Do not put TLS private keys, wallet files, or live blockchain databases in
  Docker build context, image layers, or Git.
- GHCR distributes the software only. It does not host or operate blockchain
  nodes for us.
