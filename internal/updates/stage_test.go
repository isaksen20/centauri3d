package updates

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"
)

func stageFixture(t *testing.T) (*Checker, []byte) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := []byte("test package fixture")
	const tag = "v0.3.22"
	const name = "centauri3d_0.3.22-1_arm64.deb"
	m := Manifest{
		Schema: 1, Repository: Repository, Tag: tag, ReleaseURL: site + "/releases/tag/" + tag,
		Components: map[string]Asset{"server_arm64": {
			Version: "0.3.22-1", File: name, URL: site + "/releases/download/" + tag + "/" + name,
			Size: int64(len(pkg)), SHA256: fmt.Sprintf("%x", sha256.Sum256(pkg)),
		}},
	}
	raw, _ := json.Marshal(m)
	signed, _ := json.Marshal(envelope{Manifest: raw, Signature: ed25519.Sign(key, raw)})
	return &Checker{key: pub, expires: time.Now().Add(time.Minute), manifest: m, signed: signed}, pkg
}

func waitForStage(t *testing.T, s *Stager, phase string) StageStatus {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if status := s.Status(); status.Phase == phase {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("wanted phase %q, got %+v", phase, s.Status())
	return StageStatus{}
}

func TestStageProgressOfflineRestartAndTampering(t *testing.T) {
	checker, pkg := stageFixture(t)
	dir := t.TempDir()
	stage := NewStager(t.Context(), checker, dir, "server_arm64", "0.3.21-1")
	continueDownload := make(chan struct{})
	stage.fetch = func(_ context.Context, asset Asset, file *os.File, progress func(int64)) error {
		progress(4)
		select {
		case <-continueDownload:
		case <-t.Context().Done():
			return t.Context().Err()
		}
		if err := verifyPackage(asset, bytes.NewReader(pkg), file); err != nil {
			return err
		}
		progress(int64(len(pkg) - 4))
		return nil
	}
	if err := stage.Start(); err != nil {
		t.Fatal(err)
	}
	waitForStage(t, stage, "downloading")
	for deadline := time.Now().Add(time.Second); stage.Status().Received != 4 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if status := stage.Status(); status.Received != 4 || status.Size != int64(len(pkg)) {
		t.Fatalf("wrong download progress: %+v", status)
	}
	if err := stage.Start(); !errors.Is(err, ErrStageBusy) {
		t.Fatalf("concurrent job accepted: %v", err)
	}
	close(continueDownload)
	waitForStage(t, stage, "ready")

	offline := &Checker{key: checker.key}
	recovered := NewStager(t.Context(), offline, dir, "server_arm64", "0.3.21-1")
	file, asset, err := recovered.OpenReadyPackage()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(got, pkg) || asset.Version != "0.3.22-1" {
		t.Fatalf("unexpected package: %q %+v, %v", got, asset, err)
	}
	if err := os.WriteFile(stage.path("package.deb"), bytes.Repeat([]byte{0}, len(pkg)), 0600); err != nil {
		t.Fatal(err)
	}
	if file, _, err := recovered.OpenReadyPackage(); err == nil {
		file.Close()
		t.Fatal("served a corrupted offline package")
	}
	if status := recovered.Status(); status.Phase != "failed" || status.Failure != "verify" {
		t.Fatalf("incorrect failure after tampering: %+v", status)
	}
}

func TestStageRecoveryDiscardsInterruptedPart(t *testing.T) {
	checker, _ := stageFixture(t)
	dir := t.TempDir()
	stage := NewStager(t.Context(), checker, dir, "server_arm64", "0.3.21-1")
	if err := stage.setLocked(StageStatus{Phase: "downloading", Version: "0.3.22-1"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stage.path("package.part"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered := NewStager(t.Context(), checker, dir, "server_arm64", "0.3.21-1")
	if status := recovered.Status(); status.Phase != "failed" || status.Failure != "interrupted" {
		t.Fatalf("incorrect interrupted status: %+v", status)
	}
	if _, err := os.Stat(stage.path("package.part")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted package remains: %v", err)
	}
}
