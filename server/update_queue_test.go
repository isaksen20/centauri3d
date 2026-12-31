package main

import (
	"context"
	"os"
	"testing"

	"centauri3d/internal/updates"
)

func TestAutomaticUpdatePersistsOnlyInstallIntent(t *testing.T) {
	dir := t.TempDir()
	a := &app{}
	a.autoUpdate.load(dir)
	job := autoUpdateJob{AutoInstallStatus: updates.AutoInstallStatus{Version: "0.3.29-1"}, Actor: "admin"}
	if !a.autoUpdate.setPhase(job, "submitting", "") {
		t.Fatal("could not persist handoff intent")
	}
	if info, err := os.Stat(a.autoUpdate.file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("job file is not private: %v", err)
	}
	restarted := &app{}
	restarted.autoUpdate.load(dir)
	if status := restarted.autoUpdate.status(); status.Phase != "submitting" || status.Version != job.Version {
		t.Fatalf("could not resume the recorded status: %+v", status)
	}
}

func TestAutomaticUpdateReportsFailedDownloadWithoutInstalling(t *testing.T) {
	a := &app{}
	a.autoUpdate.load(t.TempDir())
	job := autoUpdateJob{AutoInstallStatus: updates.AutoInstallStatus{Version: "0.3.29-1"}, Actor: "admin"}
	if !a.autoUpdate.setPhase(job, "waiting", "") {
		t.Fatal("could not persist job")
	}
	a.advanceAutoUpdate(context.Background())
	if status := a.autoUpdate.status(); status.Phase != "failed" || status.Active() {
		t.Fatalf("missing package did not stop the installation: %+v", status)
	}
}
