package p2p_utxo

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestThreeNodesDiscoverPeersOverMutualTLS(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, caFile := writeTestTLSIdentity(t, dir)

	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("test certificate PEM is invalid")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := certificateFingerprint(cert.Raw)

	newNode := func(name string) *Node {
		t.Helper()
		node := newTLSNode(t, filepath.Join(dir, name))
		if err := node.EnableMutualTLS(certFile, keyFile, caFile); err != nil {
			t.Fatal(err)
		}
		if err := node.SetPeerCertificatePolicy([]string{fingerprint}, nil); err != nil {
			t.Fatal(err)
		}
		return node
	}
	address := func(node *Node) string {
		t.Helper()
		node.peersMu.Lock()
		defer node.peersMu.Unlock()
		return node.listener.Addr().String()
	}

	seed := newNode("seed")
	bootstrap := newNode("bootstrap")
	joining := newNode("joining")
	defer seed.Close()
	defer bootstrap.Close()
	defer joining.Close()

	if err := seed.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.AddSeed(address(seed)); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, bootstrap, 1, 5*time.Second)

	if err := joining.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := joining.Connect(address(bootstrap)); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, joining, 2, 8*time.Second)
	waitForPeerCount(t, seed, 2, 5*time.Second)
	waitForPeerCount(t, bootstrap, 2, 5*time.Second)
}
