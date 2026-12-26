package p2pv2

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

const testGenesis = "55de6c23abc511ecb4f7fe2ab5a871dab9827e14ead6ce5e72be5ccc4d062e85"

func testConfig(network string) Config {
	return Config{
		NetworkID:        network,
		ProtocolVersion:  2,
		GenesisHash:      testGenesis,
		HandshakeTimeout: time.Second,
		ReadTimeout:      time.Second,
		WriteTimeout:     time.Second,
	}
}

func testHello() Hello {
	return Hello{Height: 0, TipHash: testGenesis}
}

func pairHandshake(t *testing.T, leftConfig, rightConfig Config) (*Session, *Session, error, error) {
	t.Helper()
	left, right := net.Pipe()
	var wg sync.WaitGroup
	wg.Add(2)
	var ls, rs *Session
	var le, re error
	go func() {
		defer wg.Done()
		ls, le = Handshake(context.Background(), left, leftConfig, testHello())
	}()
	go func() {
		defer wg.Done()
		rs, re = Handshake(context.Background(), right, rightConfig, testHello())
	}()
	wg.Wait()
	return ls, rs, le, re
}

func TestHandshakeAndMessageRoundTrip(t *testing.T) {
	left, right, le, re := pairHandshake(t, testConfig("docufank-v2-test"), testConfig("docufank-v2-test"))
	if le != nil || re != nil {
		t.Fatalf("handshake errors: left=%v right=%v", le, re)
	}
	defer left.Close()
	defer right.Close()

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- left.Send("ping", map[string]string{"nonce": "abc"})
	}()
	msg, err := right.Receive()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-sendDone; err != nil {
		t.Fatal(err)
	}
	if msg.Type != "ping" || !strings.Contains(string(msg.Payload), "abc") {
		t.Fatalf("unexpected message: %#v", msg)
	}
}

func TestHandshakeRejectsDifferentNetwork(t *testing.T) {
	left, right, le, re := pairHandshake(t, testConfig("network-a"), testConfig("network-b"))
	if left != nil || right != nil {
		t.Fatal("sessions must not be established across different networks")
	}
	if !errors.Is(le, ErrProtocol) && !errors.Is(re, ErrProtocol) {
		t.Fatalf("expected protocol error, got left=%v right=%v", le, re)
	}
}

func TestHandshakeRejectsInvalidConfig(t *testing.T) {
	a, b := net.Pipe()
	_ = b.Close()
	_, err := Handshake(context.Background(), a, Config{}, testHello())
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig, got %v", err)
	}
}

func TestHandshakeRejectsProtocolVersionMismatch(t *testing.T) {
	leftConfig := testConfig("docufank-v2-test")
	rightConfig := testConfig("docufank-v2-test")
	rightConfig.ProtocolVersion = 3
	left, right, le, re := pairHandshake(t, leftConfig, rightConfig)
	if left != nil || right != nil {
		t.Fatal("sessions must not be established across protocol versions")
	}
	if !errors.Is(le, ErrProtocol) && !errors.Is(re, ErrProtocol) {
		t.Fatalf("expected protocol error, got left=%v right=%v", le, re)
	}
}
