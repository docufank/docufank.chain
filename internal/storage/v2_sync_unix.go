//go:build !windows

package storage

import "os"

// syncV2StorageDirectory persists directory-entry changes after an atomic
// database replacement or initial creation on platforms supporting directory fsync.
func syncV2StorageDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
