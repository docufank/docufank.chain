# DOCUFANK V2 self-bootstrapping P2P

DOCUFANK V2 nodes can bootstrap from three sources:

1. Explicit host:port seeds in the existing positional argument.
2. DNS SRV records for _docufank._tcp.<domain>.
3. A local peer-store JSON file containing previously discovered endpoints.

The peer store contains only public network endpoints. It never stores wallet keys, TLS private keys, certificates, or chain data. Writes use a temporary file and atomic rename; the file is created with owner-only permissions.

## Start a node with a persistent peer store

~~~bash
docufank serve-v2 0.0.0.0:18334 "" chain-v2.json \
  --tls-cert node.crt --tls-key node.key --tls-ca network-ca.crt \
  --tls-allowlist allowed-peers.txt --tls-revoked revoked-peers.txt \
  --peer-store data/peers.json
~~~

Existing command positional arguments remain unchanged. If the peer-store file does not exist, the node starts with an empty store. Known endpoints are loaded on startup and saved on graceful shutdown.

## DNS SRV bootstrap

Publish one or more SRV records under the DNS seed domain:

- Service: _docufank
- Protocol: _tcp
- Target: a hostname included in the peer certificate SAN
- Port: the node's public P2P TCP port (normally 18334)

Example DNS record:

~~~dns
_docufank._tcp.seed.example.org. 300 IN SRV 10 5 18334 node1.example.org.
~~~

Start with one or more DNS seed domains:

~~~bash
docufank serve-v2 0.0.0.0:18334 "" chain-v2.json \
  --tls-cert node.crt --tls-key node.key --tls-ca network-ca.crt \
  --tls-allowlist allowed-peers.txt \
  --peer-store data/peers.json \
  --dns-seed seed.example.org
~~~

Repeat --dns-seed to configure multiple domains. SRV target hostnames are used for TLS server-name verification; nodes do not downgrade to plaintext.

## Important operational notes

- DNS is only a discovery mechanism. It does not host or run a blockchain node.
- At least one reachable, correctly configured peer must initially exist.
- Public peers need reachable TCP port forwarding/firewall rules.
- Every peer must trust the network CA and satisfy the configured certificate fingerprint allowlist. A DNS record does not bypass mutual TLS.
- Peer discovery is bounded. A node accepts at most 128 known seed endpoints and the protocol advertises at most 32 endpoints in a peer response.
- This feature does not change Genesis, consensus, block rewards, supply, wallet data, or transaction rules.
- Do not expose a public node without a managed certificate issuance and revocation process. Revocation changes apply to new TLS handshakes; existing connections must be recycled.