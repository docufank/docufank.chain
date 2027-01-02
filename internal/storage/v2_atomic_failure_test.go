package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var errInjectedV2StorageFailure = errors.New("injected V2 storage failure")

type failingV2TempFile struct {
	v2TempFile
	failAt string
}

func (f failingV2TempFile) Chmod(mode os.FileMode) error {
	if f.failAt == "chmod" {
		return errInjectedV2StorageFailure
	}
	return f.v2TempFile.Chmod(mode)
}

func (f failingV2TempFile) Write(data []byte) (int, error) {
	if f.failAt == "write" {
		return 0, errInjectedV2StorageFailure
	}
	return f.v2TempFile.Write(data)
}

func (f failingV2TempFile) Sync() error {
	if f.failAt == "file-sync" {
		return errInjectedV2StorageFailure
	}
	return f.v2TempFile.Sync()
}

func (f failingV2TempFile) Close() error {
	if f.failAt == "close" {
		_ = f.v2TempFile.Close()
		return errInjectedV2StorageFailure
	}
	return f.v2TempFile.Close()
}

func TestSaveV2FailurePreservesPreviousDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")
	previous, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveV2(path, previous); err != nil {
		t.Fatal(err)
	}
	next, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	next.UTXOs[0].Output.Value++
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	stages := []string{"mkdir", "create", "chmod", "write", "file-sync", "close", "rename"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			ops := defaultV2FileOps()
			switch stage {
			case "mkdir":
				ops.mkdirAll = func(string, os.FileMode) error {
					return errInjectedV2StorageFailure
				}
			case "create":
				ops.createTemp = func(string, string) (v2TempFile, error) {
					return nil, errInjectedV2StorageFailure
				}
			case "chmod", "write", "file-sync", "close":
				create := ops.createTemp
				ops.createTemp = func(dir, pattern string) (v2TempFile, error) {
					file, createErr := create(dir, pattern)
					if createErr != nil {
						return nil, createErr
					}
					return failingV2TempFile{v2TempFile: file, failAt: stage}, nil
				}
			case "rename":
				ops.rename = func(string, string) error {
					return errInjectedV2StorageFailure
				}
			}
			if err := saveV2Atomic(path, data, ops); err == nil {
				t.Fatal("injected failure unexpectedly succeeded")
			}
			loaded, loadErr := LoadV2(path)
			if loadErr != nil {
				t.Fatalf("previous database was damaged: %v", loadErr)
			}
			if loaded.GenesisHash != previous.GenesisHash ||
				loaded.TotalIssued != previous.TotalIssued ||
				len(loaded.Blocks) != len(previous.Blocks) ||
				len(loaded.UTXOs) != len(previous.UTXOs) ||
				loaded.UTXOs[0].Output.Value != previous.UTXOs[0].Output.Value {
				t.Fatalf("previous database changed after %s failure", stage)
			}
		})
	}
}

func TestSaveV2DirectorySyncFailureReportsUncertainDurability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")
	previous, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveV2(path, previous); err != nil {
		t.Fatal(err)
	}
	next, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	next.UTXOs[0].Output.Value++
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	ops := defaultV2FileOps()
	ops.syncDir = func(string) error {
		return errInjectedV2StorageFailure
	}
	if err := saveV2Atomic(path, data, ops); err == nil {
		t.Fatal("directory sync failure was not reported")
	}
	loaded, err := LoadV2(path)
	if err != nil {
		t.Fatalf("renamed database is not readable: %v", err)
	}
	if loaded.GenesisHash != next.GenesisHash ||
		loaded.UTXOs[0].Output.Value != next.UTXOs[0].Output.Value {
		t.Fatal("expected new database to be visible after successful rename")
	}
}
