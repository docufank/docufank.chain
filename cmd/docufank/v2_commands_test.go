package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseV2TransportOptions(t *testing.T) {
	args, options, err := parseV2TransportOptions([]string{
		"127.0.0.1:18334", "127.0.0.1:18335", "chain-v2.json",
		"--tls-cert", "node.crt", "--tls-key", "node.key", "--tls-ca", "ca.crt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 3 || args[0] != "127.0.0.1:18334" || args[2] != "chain-v2.json" {
		t.Fatalf("positional arguments changed: %#v", args)
	}
	if options.certFile != "node.crt" || options.keyFile != "node.key" || options.caFile != "ca.crt" {
		t.Fatalf("TLS options parsed incorrectly: %#v", options)
	}
}

func TestParseV2TransportOptionsRejectsPartialTLS(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{"--tls-cert", "node.crt"})
	if err == nil {
		t.Fatal("expected incomplete TLS configuration to be rejected")
	}
}

func TestParseV2TransportOptionsRejectsUnknownTLSFlag(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{"--tls-insecure"})
	if err == nil {
		t.Fatal("expected unknown TLS option to be rejected")
	}
}

func TestParseV2TransportOptionsIncludesPeerPolicyFiles(t *testing.T) {
	args, options, err := parseV2TransportOptions([]string{
		"127.0.0.1:18334",
		"--tls-cert", "node.crt", "--tls-key", "node.key", "--tls-ca", "ca.crt",
		"--tls-allowlist", "allowed.txt", "--tls-revoked", "revoked.txt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 1 || args[0] != "127.0.0.1:18334" {
		t.Fatalf("positional arguments changed: %#v", args)
	}
	if options.allowlistFile != "allowed.txt" || options.revokedFile != "revoked.txt" {
		t.Fatalf("peer policy files parsed incorrectly: %#v", options)
	}
}

func TestParseV2TransportOptionsRequiresTLSForPeerPolicy(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{"--tls-allowlist", "allowed.txt"})
	if err == nil {
		t.Fatal("peer policy without TLS must be rejected")
	}
}

func TestParseV2TransportOptionsRequiresAllowlistForRevocations(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{
		"--tls-cert", "node.crt", "--tls-key", "node.key", "--tls-ca", "ca.crt",
		"--tls-revoked", "revoked.txt",
	})
	if err == nil {
		t.Fatal("revocation file without allowlist must be rejected")
	}
}

func TestReadV2FingerprintFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.txt")
	content := "# authorized peer certificates\n\nAA:BB\n  ccdd  \n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readV2FingerprintFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "AA:BB" || got[1] != "ccdd" {
		t.Fatalf("unexpected fingerprints: %#v", got)
	}
}

func TestReadV2FingerprintFileRejectsMissingFile(t *testing.T) {
	_, err := readV2FingerprintFile(filepath.Join(t.TempDir(), "missing.txt"))
	if err == nil {
		t.Fatal("missing fingerprint file must return an error")
	}
}

func TestParseV2TransportOptionsRejectsDuplicateFlags(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{
		"--tls-cert", "first.crt", "--tls-cert", "second.crt",
		"--tls-key", "node.key", "--tls-ca", "ca.crt",
	})
	if err == nil {
		t.Fatal("duplicate TLS options must be rejected")
	}
}
