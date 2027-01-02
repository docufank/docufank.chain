//go:build windows

package storage

// Windows does not expose a portable directory FlushFileBuffers operation
// through the Go standard library. The database file is flushed before rename;
// directory-entry durability therefore follows Windows filesystem semantics.
func syncV2StorageDirectory(string) error {
	return nil
}
