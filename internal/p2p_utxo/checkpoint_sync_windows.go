//go:build windows

package p2p_utxo

// The Go standard library does not expose a portable directory FlushFileBuffers
// operation on Windows. The checkpoint file itself is flushed before rename;
// directory metadata durability remains subject to Windows filesystem semantics.
func syncCheckpointDirectory(string) error {
	return nil
}
