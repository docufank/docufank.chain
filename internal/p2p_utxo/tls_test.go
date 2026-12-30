package p2p_utxo

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

func writeTestTLSIdentity(t *testing.T, dir string) (string, string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "docufank-p2p-test"},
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
	caPath := filepath.Join(dir, "ca.crt")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	for path, data := range map[string][]byte{certPath: certPEM, caPath: certPEM, keyPath: keyPEM} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return certPath, keyPath, caPath
}

func newTLSNode(t *testing.T, dir string) *Node {
	t.Helper()
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(db, filepath.Join(dir, "chain.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

func TestMutualTLSConnectsV2Peers(t *testing.T) {
	dir := t.TempDir()
	cert, key, ca := writeTestTLSIdentity(t, dir)
	server := newTLSNode(t, dir)
	client := newTLSNode(t, dir)
	defer server.Close()
	defer client.Close()
	if err := server.EnableMutualTLS(cert, key, ca); err != nil {
		t.Fatal(err)
	}
	if err := client.EnableMutualTLS(cert, key, ca); err != nil {
		t.Fatal(err)
	}
	certPEM, err := os.ReadFile(cert)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("test certificate PEM is invalid")
	}
	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := certificateFingerprint(parsed.Raw)
	if err := server.SetPeerCertificatePolicy([]string{fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.SetPeerCertificatePolicy([]string{fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address := server.listener.Addr().String()
	server.peersMu.Unlock()
	if err := client.Connect(address); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if server.Peers() == 1 && client.Peers() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("mutual TLS peers did not complete protocol handshake (server=%d client=%d)", server.Peers(), client.Peers())
}

func TestPlaintextWildcardListenerIsRejected(t *testing.T) {
	node := newTLSNode(t, t.TempDir())
	defer node.Close()
	if err := node.Listen(":0"); err == nil {
		t.Fatal("wildcard plaintext listener must be rejected")
	}
}

func TestPlaintextLoopbackListenerRemainsAvailableForLocalTests(t *testing.T) {
	node := newTLSNode(t, t.TempDir())
	defer node.Close()
	if err := node.Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("loopback listener rejected: %v", err)
	}
}

func TestPeerCertificatePolicyRejectsUnknownAndRevokedCertificates(t *testing.T) {
	node := newTLSNode(t, t.TempDir())
	defer node.Close()
	certPEM, _, _ := writeTestTLSIdentity(t, t.TempDir())
	data, err := os.ReadFile(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("test certificate PEM is invalid")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := certificateFingerprint(cert.Raw)

	if err := node.SetPeerCertificatePolicy([]string{strings.Repeat("0", 64)}, nil); err != nil {
		t.Fatal(err)
	}
	state := tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	if err := node.verifyPeerCertificate(state); err == nil {
		t.Fatal("certificate outside allowlist was accepted")
	}
	if err := node.SetPeerCertificatePolicy([]string{fingerprint}, []string{fingerprint}); err != nil {
		t.Fatal(err)
	}
	if err := node.verifyPeerCertificate(state); err == nil {
		t.Fatal("revoked certificate was accepted")
	}
	if err := node.SetPeerCertificatePolicy([]string{strings.ToUpper(fingerprint[:2]) + ":" + fingerprint[2:]}, nil); err != nil {
		t.Fatal(err)
	}
	if err := node.SetPeerCertificatePolicy([]string{"not-a-fingerprint"}, nil); err == nil {
		t.Fatal("malformed fingerprint was accepted")
	}
	if err := node.SetPeerCertificatePolicy(nil, nil); err == nil {
		t.Fatal("empty allowlist was accepted")
	}
}

// TestPeerCertificatePolicyRejectsTLSHandshakes verifies that the policy is
// enforced by the TLS transport itself, not only by the fingerprint helper.
func TestPeerCertificatePolicyRejectsTLSHandshakes(t *testing.T) {
	for _, test := range []struct {
		name    string
		revoked bool
	}{
		{name: "certificate_not_allowlisted"},
		{name: "certificate_revoked", revoked: true},
	} {
		t.Run(test.name, func(t *testing.T) {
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

			server := newTLSNode(t, dir)
			client := newTLSNode(t, dir)
			defer server.Close()
			defer client.Close()
			if err := server.EnableMutualTLS(certFile, keyFile, caFile); err != nil {
				t.Fatal(err)
			}
			if err := client.EnableMutualTLS(certFile, keyFile, caFile); err != nil {
				t.Fatal(err)
			}

			allowed := []string{strings.Repeat("0", 64)}
			var revoked []string
			if test.revoked {
				allowed = []string{fingerprint}
				revoked = []string{fingerprint}
			}
			if err := server.SetPeerCertificatePolicy(allowed, revoked); err != nil {
				t.Fatal(err)
			}
			if err := server.Listen("127.0.0.1:0"); err != nil {
				t.Fatal(err)
			}
			server.peersMu.Lock()
			address := server.listener.Addr().String()
			server.peersMu.Unlock()

			// In TLS 1.3, the client can finish its side of the handshake
			// before the server reports a client-certificate policy failure.
			// The security property is that the rejected peer never completes
			// the DOCU P2P protocol handshake or becomes a ready peer.
			if err := client.Connect(address); err != nil {
				return
			}
			time.Sleep(500 * time.Millisecond)
			if got := server.Peers(); got != 0 {
				t.Fatalf("server accepted rejected certificate as a ready peer: %d", got)
			}
			if got := client.Peers(); got != 0 {
				t.Fatalf("client retained rejected TLS connection as a ready peer: %d", got)
			}
		})
	}
}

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
