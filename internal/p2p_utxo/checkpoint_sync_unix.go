//go:build !windows

package p2p_utxo

import "os"

func syncCheckpointDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
