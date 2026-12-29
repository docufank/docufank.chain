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

Create a persistent directory on the host, then initialize a V2 database in
that directory. Initialization is deliberately a separate command: containers
must not silently create or replace chain state when they start.

```sh
mkdir -p "$PWD/docufank-data"
docker run --rm \
  -v "$PWD/docufank-data:/data" \
  ghcr.io/docufank/docufank-node:latest \
  init-v2 /data/chain-v2.json
```

The program refuses to initialize over an existing database. Back up the
database before any manual maintenance.

## Run the P2P node

```sh
docker run -d \
  --name docufank-node \
  --restart unless-stopped \
  -p 18334:18334/tcp \
  -v "$PWD/docufank-data:/data" \
  ghcr.io/docufank/docufank-node:latest
```

The default container command is:

```sh
docufank serve-v2 0.0.0.0:18334 "" /data/chain-v2.json
```

The empty seed argument means no seed peer is configured yet. Add known,
trusted peers by replacing the command, for example:

```sh
docker run -d \
  --name docufank-node \
  --restart unless-stopped \
  -p 18334:18334/tcp \
  -v "$PWD/docufank-data:/data" \
  ghcr.io/docufank/docufank-node:latest \
  serve-v2 0.0.0.0:18334 "peer.example.org:18334" /data/chain-v2.json
```

Do not expose a node to the public internet until its peer TLS identity and
allowlist are configured. For production peer connections, mount the node's
certificate, private key, CA certificate, allowlist, and optional revocation
file read-only, then pass the corresponding `--tls-cert`, `--tls-key`,
`--tls-ca`, `--tls-allowlist`, and `--tls-revoked` flags after the
positional arguments. Keep private keys outside the image and repository.

The container runs as an unprivileged user. Ensure the host data directory is
writable by the container user (UID 65532), for example on Linux:

```sh
sudo chown -R 65532:65532 "$PWD/docufank-data"
```

## Docker Compose

Create `compose.yaml`:

```yaml
services:
  docufank-node:
    image: ghcr.io/docufank/docufank-node:latest
    container_name: docufank-node
    restart: unless-stopped
    command:
      - serve-v2
      - 0.0.0.0:18334
      - ""
      - /data/chain-v2.json
    ports:
      - "18334:18334/tcp"
    volumes:
      - ./docufank-data:/data
```

Initialize the database before the first `docker compose up -d` using the
one-time initialization command above.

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
- A node behind NAT/CGNAT may make outbound peer connections but may not accept
  inbound connections. At least some reachable community nodes are needed for
  reliable peer discovery; this design does not magically create bootnodes.
- Do not put TLS private keys, wallet files, or live blockchain databases in
  Docker build context, image layers, or Git.
- GHCR distributes the software only. It does not host or operate blockchain
  nodes for us.
