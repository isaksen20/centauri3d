package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestInstallStateDetectsInterruptedWork(t *testing.T) {
	dir := t.TempDir()
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0640)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if err := saveInstallState(dir, installStatus{Phase: "installing", Version: "0.3.26-1"}); err != nil {
		t.Fatal(err)
	}
	if state := installState(dir); state.Phase != "installing" || !state.BlocksWork() {
		t.Fatalf("active job was not protected: %+v", state)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if state := installState(dir); state.Phase != "recovery" || state.Failure != "interrupted" || !state.BlocksWork() {
		t.Fatalf("interrupted job reported as healthy: %+v", state)
	}
}

func TestUpdateBackupKeepsConfigurationPrivate(t *testing.T) {
	source, state := t.TempDir(), t.TempDir()
	path := filepath.Join(source, "credentials.json")
	for _, value := range []string{"old-data", "new-data"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if err := backupUpdateSettings(source, state); err != nil {
			t.Fatal(err)
		}
		backup := filepath.Join(state, "previous-config", "credentials.json")
		content, err := os.ReadFile(backup)
		if err != nil || string(content) != value {
			t.Fatalf("backup mismatch: %q, %v", content, err)
		}
		info, err := os.Stat(backup)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("backup is not private: %v", err)
		}
	}
}
