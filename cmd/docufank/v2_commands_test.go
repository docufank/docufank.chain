package main

import "testing"

func TestParseV2TransportOptions(t *testing.T) {
	args, options, err := parseV2TransportOptions([]string{
		"127.0.0.1:18334", "127.0.0.1:18335", "chain-v2.json",
		"--tls-cert", "node.crt", "--tls-key", "node.key", "--tls-ca", "ca.crt",
	})
	if err != nil { t.Fatal(err) }
	if len(args) != 3 || args[0] != "127.0.0.1:18334" || args[2] != "chain-v2.json" {
		t.Fatalf("positional arguments changed: %#v", args)
	}
	if options.certFile != "node.crt" || options.keyFile != "node.key" || options.caFile != "ca.crt" {
		t.Fatalf("TLS options parsed incorrectly: %#v", options)
	}
}

func TestParseV2TransportOptionsRejectsPartialTLS(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{"--tls-cert", "node.crt"})
	if err == nil { t.Fatal("expected incomplete TLS configuration to be rejected") }
}

func TestParseV2TransportOptionsRejectsUnknownTLSFlag(t *testing.T) {
	_, _, err := parseV2TransportOptions([]string{"--tls-insecure"})
	if err == nil { t.Fatal("expected unknown TLS option to be rejected") }
}
