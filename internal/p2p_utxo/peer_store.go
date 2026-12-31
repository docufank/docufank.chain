package p2p_utxo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// LoadPeerStore loads previously discovered bootstrap addresses and starts
// reconnect loops for them. Missing files are treated as an empty peer store.
func (n *Node) LoadPeerStore(path string) error {
	if path == "" {
		return errors.New("peer store path is empty")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read peer store: %w", err)
	}
	if len(data) > 1<<20 {
		return errors.New("peer store exceeds 1 MiB")
	}
	var stored struct {
		Version   int      `json:"version"`
		Addresses []string `json:"addresses"`
	}
	if err := strictJSON(data, &stored); err != nil {
		return fmt.Errorf("decode peer store: %w", err)
	}
	if stored.Version != 1 || len(stored.Addresses) > 128 {
		return errors.New("unsupported or oversized peer store")
	}
	for _, address := range stored.Addresses {
		if err := n.AddSeed(address); err != nil {
			return fmt.Errorf("invalid stored peer %q: %w", address, err)
		}
	}
	return nil
}

// SavePeerStore atomically persists the node's bounded known-peer list.
// Only explicitly learned/configured seed endpoints are stored; private keys
// and TLS material are never written to this file.
func (n *Node) SavePeerStore(path string) error {
	if path == "" {
		return errors.New("peer store path is empty")
	}
	n.seedMu.Lock()
	addresses := make([]string, 0, len(n.seeds))
	for address := range n.seeds {
		addresses = append(addresses, address)
	}
	n.seedMu.Unlock()
	sort.Strings(addresses)
	if len(addresses) > 128 {
		return errors.New("known peer list exceeds storage limit")
	}
	data, err := json.MarshalIndent(struct {
		Version   int      `json:"version"`
		Addresses []string `json:"addresses"`
	}{Version: 1, Addresses: addresses}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode peer store: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create peer store directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".peers-*.tmp")
	if err != nil {
		return fmt.Errorf("create peer store temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure peer store temporary file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write peer store: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync peer store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close peer store: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace peer store: %w", err)
	}
	return nil
}
