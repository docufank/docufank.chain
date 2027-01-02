package p2p_utxo

import (
	"errors"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

var errInjectedCheckpointFailure = errors.New("injected checkpoint storage failure")

type failingCheckpointFile struct {
	checkpointTempFile
	failAt string
}

func (f failingCheckpointFile) Chmod(mode os.FileMode) error {
	if f.failAt == "chmod" { return errInjectedCheckpointFailure }
	return f.checkpointTempFile.Chmod(mode)
}
func (f failingCheckpointFile) Write(data []byte) (int, error) {
	if f.failAt == "write" { return 0, errInjectedCheckpointFailure }
	return f.checkpointTempFile.Write(data)
}
func (f failingCheckpointFile) Sync() error {
	if f.failAt == "file-sync" { return errInjectedCheckpointFailure }
	return f.checkpointTempFile.Sync()
}
func (f failingCheckpointFile) Close() error {
	if f.failAt == "close" { _ = f.checkpointTempFile.Close(); return errInjectedCheckpointFailure }
	return f.checkpointTempFile.Close()
}

func TestSaveSyncCheckpointFailurePreservesPreviousCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.checkpoint")
	previous := checkpointForTest(t, 1)
	next := checkpointForTest(t, 3)
	if err := SaveSyncCheckpoint(path, previous); err != nil { t.Fatal(err) }
	data, err := jsonMarshalCheckpoint(next)
	if err != nil { t.Fatal(err) }

	stages := []string{"mkdir", "create", "chmod", "write", "file-sync", "close", "rename"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			ops := defaultCheckpointFileOps()
			switch stage {
			case "mkdir":
				ops.mkdirAll = func(string, os.FileMode) error { return errInjectedCheckpointFailure }
			case "create":
				ops.createTemp = func(string, string) (checkpointTempFile, error) { return nil, errInjectedCheckpointFailure }
			case "chmod", "write", "file-sync", "close":
				create := ops.createTemp
				ops.createTemp = func(dir, pattern string) (checkpointTempFile, error) {
					file, createErr := create(dir, pattern)
					if createErr != nil { return nil, createErr }
					return failingCheckpointFile{checkpointTempFile:file, failAt:stage}, nil
				}
			case "rename":
				ops.rename = func(string, string) error { return errInjectedCheckpointFailure }
			}
			if err := saveSyncCheckpointAtomic(path, data, ops); err == nil {
				t.Fatal("injected failure unexpectedly succeeded")
			}
			loaded, loadErr := LoadSyncCheckpoint(path)
			if loadErr != nil { t.Fatalf("previous checkpoint was damaged: %v", loadErr) }
			if loaded.RemoteTip != previous.RemoteTip {
				t.Fatalf("previous checkpoint was replaced after %s failure", stage)
			}
		})
	}
}

func TestSaveSyncCheckpointDirectorySyncFailureReportsUncertainDurability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.checkpoint")
	previous := checkpointForTest(t, 1)
	next := checkpointForTest(t, 2)
	if err := SaveSyncCheckpoint(path, previous); err != nil { t.Fatal(err) }
	data, err := jsonMarshalCheckpoint(next)
	if err != nil { t.Fatal(err) }
	ops := defaultCheckpointFileOps()
	ops.syncDir = func(string) error { return errInjectedCheckpointFailure }
	if err := saveSyncCheckpointAtomic(path, data, ops); err == nil {
		t.Fatal("directory sync failure was not reported")
	}
	loaded, err := LoadSyncCheckpoint(path)
	if err != nil { t.Fatalf("renamed checkpoint is not readable: %v", err) }
	if loaded.RemoteTip != next.RemoteTip {
		t.Fatal("expected new checkpoint to be visible after successful rename")
	}
}

func jsonMarshalCheckpoint(checkpoint *SyncCheckpoint) ([]byte, error) {
	return json.Marshal(checkpoint)
}
