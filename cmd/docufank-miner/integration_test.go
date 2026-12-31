package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/p2p_utxo"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func writeMinerTestTLSIdentity(t *testing.T, dir string) (string, string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(42),
		Subject:               pkix.Name{CommonName: "docufank-miner-integration-test"},
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "peer.crt")
	keyPath := filepath.Join(dir, "peer.key")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	for path, data := range map[string][]byte{certPath: certPEM, keyPath: keyPEM} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return certPath, keyPath, certPath
}

func newMinerIntegrationNode(t *testing.T, dir, name string, cert, key, ca string) (*p2p_utxo.Node, string) {
	t.Helper()
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".json")
	if err := storage.SaveV2(path, db); err != nil {
		t.Fatal(err)
	}
	node, err := p2p_utxo.NewNode(db, path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	if err := node.EnableMutualTLS(cert, key, ca); err != nil {
		t.Fatal(err)
	}
	return node, path
}

func waitForMinerNodeHeight(t *testing.T, node *p2p_utxo.Node, height uint64, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if node.Height() >= height {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("remote node height=%d, want at least %d", node.Height(), height)
}

func TestExternalMinerSubmitsOverAPIAndBlockRelaysToMutualTLSPeer(t *testing.T) {
	dir := t.TempDir()
	cert, key, ca := writeMinerTestTLSIdentity(t, dir)
	apiNode, apiPath := newMinerIntegrationNode(t, dir, "api-node", cert, key, ca)
	peerNode, peerPath := newMinerIntegrationNode(t, dir, "peer-node", cert, key, ca)
	defer apiNode.Close()
	defer peerNode.Close()

	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	apiNodeAddress := reserved.Addr().String()
	_ = reserved.Close()
	if err := apiNode.Listen(apiNodeAddress); err != nil {
		t.Fatal(err)
	}
	if err := peerNode.Connect(apiNodeAddress); err != nil {
		t.Fatalf("connect second node over mutual TLS: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (apiNode.Peers() != 1 || peerNode.Peers() != 1) {
		time.Sleep(10 * time.Millisecond)
	}
	if apiNode.Peers() != 1 || peerNode.Peers() != 1 {
		t.Fatalf("mutual TLS peers not ready (API=%d peer=%d)", apiNode.Peers(), peerNode.Peers())
	}

	const token = "external-miner-integration-token-0123456789"
	handler, err := p2p_utxo.NewMiningAPIHandler(apiNode, token)
	if err != nil {
		t.Fatal(err)
	}
	apiServer := httptest.NewServer(handler)
	defer apiServer.Close()
	client, err := newAPIClient(apiServer.URL, token)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	job, err := client.getTemplate(ctx, utxoblock.GenesisWalletAddress)
	if err != nil {
		t.Fatalf("external miner get template: %v", err)
	}
	if job.NetworkID != p2p_utxo.NetworkID {
		t.Fatalf("template network=%q, want %q", job.NetworkID, p2p_utxo.NetworkID)
	}
	var hashes atomic.Uint64
	solution, err := searchNonce(ctx, job.Template, 2, &hashes)
	if err != nil {
		t.Fatalf("external miner nonce search: %v", err)
	}
	result, status, err := client.submit(ctx, job.JobID, solution)
	if err != nil {
		t.Fatalf("external miner submit (HTTP %d): %v", status, err)
	}
	if status != 202 || !result.Accepted {
		t.Fatalf("submit status=%d result=%+v", status, result)
	}

	waitForMinerNodeHeight(t, peerNode, result.Height, 8*time.Second)
	remote, _, err := storage.LoadV2Verified(peerPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("remote peer chain failed full replay: %v", err)
	}
	if remote.Blocks[len(remote.Blocks)-1].Hash != result.Hash {
		t.Fatalf("remote tip=%s, accepted miner block=%s", remote.Blocks[len(remote.Blocks)-1].Hash, result.Hash)
	}
	local, _, err := storage.LoadV2Verified(apiPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("API node chain failed full replay: %v", err)
	}
	if local.Blocks[len(local.Blocks)-1].Hash != result.Hash {
		t.Fatal("API node did not persist the submitted miner block")
	}
	if strings.TrimSpace(result.Hash) == "" || hashes.Load() == 0 {
		t.Fatal("external miner did not produce a hashed solution")
	}
}
