package p2p_utxo

import (
	"bufio"
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

func newFaultTestNode(t *testing.T) (*Node, string) {
	t.Helper()
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(db, filepath.Join(t.TempDir(), "fault-node.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = node.Close() })
	if err := node.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	node.peersMu.Lock()
	address := node.listener.Addr().String()
	node.peersMu.Unlock()
	return node, address
}

func dialAndReadVersion(t *testing.T, address string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	reader := bufio.NewReader(conn)
	if _, err := reader.ReadString('\n'); err != nil {
		_ = conn.Close()
		t.Fatalf("read server version handshake: %v", err)
	}
	return conn, reader
}

func waitForNoActivePeers(t *testing.T, node *Node) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		node.guard.mu.Lock()
		active := node.guard.active
		node.guard.mu.Unlock()
		if node.Peers() == 0 && active == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	node.guard.mu.Lock()
	active := node.guard.active
	node.guard.mu.Unlock()
	t.Fatalf("peer cleanup timed out: ready=%d active=%d", node.Peers(), active)
}

func TestFaultInjectionMalformedAndOversizedFramesReleasePeerResources(t *testing.T) {
	tests := []struct {
		name string
		send func(net.Conn) error
	}{
		{
			name: "truncated JSON",
			send: func(conn net.Conn) error {
				_, err := fmt.Fprintln(conn, `{"type":"version","payload":`)
				return err
			},
		},
		{
			name: "unknown protocol field",
			send: func(conn net.Conn) error {
				_, err := fmt.Fprintln(conn, `{"type":"verack","payload":{"accepted":true,"extra":1}}`)
				return err
			},
		},
		{
			name: "oversized frame",
			send: func(conn net.Conn) error {
				frame := make([]byte, MaxMessageSize+1)
				for i := range frame {
					frame[i] = 'x'
				}
				frame[len(frame)-1] = '\n'
				_, err := conn.Write(frame)
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			node, address := newFaultTestNode(t)
			conn, _ := dialAndReadVersion(t, address)
			if err := test.send(conn); err != nil {
				_ = conn.Close()
				t.Fatalf("inject fault: %v", err)
			}
			_ = conn.Close()
			waitForNoActivePeers(t, node)
		})
	}
}

func TestAbruptHandshakeDisconnectDoesNotBlockHealthyReconnect(t *testing.T) {
	node, address := newFaultTestNode(t)
	conn, _ := dialAndReadVersion(t, address)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	waitForNoActivePeers(t, node)

	// A subsequent well-formed connection must still be admitted after the
	// interrupted handshake has released its per-IP and global quotas.
	healthy, _ := dialAndReadVersion(t, address)
	defer healthy.Close()
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}
}
