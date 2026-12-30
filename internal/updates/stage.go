package updates

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type StageStatus struct {
	Phase    string    `json:"phase"`
	Version  string    `json:"version,omitempty"`
	File     string    `json:"file,omitempty"`
	Received int64     `json:"received,omitempty"`
	Size     int64     `json:"size,omitempty"`
	Changed  time.Time `json:"changed"`
	Failure  string    `json:"failure,omitempty"`
}

var ErrStageBusy = errors.New("En oppdateringsnedlasting pågår allerede")
var ErrStageUnavailable = errors.New("Ingen verifisert serverpakke er klar")

type Stager struct {
	mu        sync.Mutex
	ctx       context.Context
	checker   *Checker
	dir       string
	component string
	installed string
	status    StageStatus
	fetch     func(context.Context, Asset, *os.File, func(int64)) error
}

func NewStager(ctx context.Context, checker *Checker, dir, component, installed string) *Stager {
	s := &Stager{
		ctx: ctx, checker: checker, dir: dir, component: component, installed: installed,
		status: StageStatus{Phase: "idle"}, fetch: download,
	}
	if data, err := os.ReadFile(s.path("status.json")); err == nil {
		if json.Unmarshal(data, &s.status) != nil {
			s.status = StageStatus{Phase: "idle"}
		}
	}
	_ = os.Remove(s.path("package.part"))
	switch s.status.Phase {
	case "checking", "downloading":
		_ = s.setLocked(StageStatus{Phase: "failed", Version: s.status.Version, Failure: "interrupted"})
	case "ready":
		if _, _, err := s.releaseOnDisk(); err != nil {
			_ = s.setLocked(StageStatus{Phase: "idle"})
		}
	}
	return s
}

func (s *Stager) path(name string) string { return filepath.Join(s.dir, name) }

func (s *Stager) Status() StageStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Stager) setLocked(next StageStatus) error {
	next.Changed = time.Now().UTC()
	data, err := json.Marshal(next)
	if err == nil {
		err = s.write("status.json", data)
	}
	if err == nil {
		s.status = next
	}
	return err
}

func (s *Stager) write(name string, data []byte) error {
	file, err := os.CreateTemp(s.dir, ".stage-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.path(name))
}

func (s *Stager) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Phase == "checking" || s.status.Phase == "downloading" {
		return ErrStageBusy
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	if err := s.setLocked(StageStatus{Phase: "checking"}); err != nil {
		return err
	}
	go s.run()
	return nil
}

func (s *Stager) run() {
	s.checker.Lock()
	release, err := s.checker.checkLocked(s.ctx, s.component, s.installed, false)
	signed := s.checker.signed
	s.checker.Unlock()
	if err != nil || len(signed) == 0 {
		s.fail("release")
		return
	}
	if !release.Available {
		s.fail("no_update")
		return
	}

	asset := release.Latest
	s.mu.Lock()
	err = s.setLocked(StageStatus{Phase: "downloading", Version: asset.Version, Size: asset.Size})
	s.mu.Unlock()
	if err != nil {
		s.fail("storage")
		return
	}

	if err := s.savePackage(asset, signed); err != nil {
		s.fail("download")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.setLocked(StageStatus{Phase: "ready", Version: asset.Version, File: asset.File, Received: asset.Size, Size: asset.Size}); err != nil {
		s.status.Phase = "failed"
		s.status.Failure = "storage"
	}
}

func (s *Stager) fail(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.setLocked(StageStatus{Phase: "failed", Version: s.status.Version, Failure: reason}); err != nil {
		s.status.Phase, s.status.Failure = "failed", "storage"
	}
}

func (s *Stager) savePackage(asset Asset, signed []byte) error {
	file, err := os.OpenFile(s.path("package.part"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = s.fetch(s.ctx, asset, file, func(n int64) {
		s.mu.Lock()
		s.status.Received = min(s.status.Received+n, s.status.Size)
		s.mu.Unlock()
	})
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = s.write("release-signed.json", signed); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.path("package.deb"))
}

func (s *Stager) releaseOnDisk() (Asset, []byte, error) {
	manifest, err := os.Open(s.path("release-signed.json"))
	if err != nil {
		return Asset{}, nil, err
	}
	defer manifest.Close()
	signed, err := io.ReadAll(io.LimitReader(manifest, maxEnvelope+1))
	if err != nil {
		return Asset{}, nil, err
	}
	verified, err := verifyEnvelope(signed, s.checker.key)
	if err != nil {
		return Asset{}, nil, err
	}
	release, err := verified.Check(s.component, s.installed)
	if err != nil || !release.Available || release.Latest.Version != s.status.Version {
		return Asset{}, nil, ErrStageUnavailable
	}
	return release.Latest, signed, nil
}

// OpenReadyPackage revalidates the saved package using the signed release, even offline.
func (s *Stager) OpenReadyPackage() (*os.File, Asset, error) {
	file, asset, _, err := s.OpenReadyRelease()
	return file, asset, err
}

func (s *Stager) OpenReadyRelease() (*os.File, Asset, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Phase != "ready" {
		return nil, Asset{}, nil, ErrStageUnavailable
	}
	asset, signed, err := s.releaseOnDisk()
	if err != nil {
		_ = s.setLocked(StageStatus{Phase: "failed", Version: s.status.Version, Failure: "verify"})
		return nil, Asset{}, nil, err
	}
	file, err := os.Open(s.path("package.deb"))
	if err == nil {
		err = verifyPackage(asset, file, io.Discard)
		if err == nil {
			_, err = file.Seek(0, io.SeekStart)
		}
		if err != nil {
			file.Close()
		}
	}
	if err != nil {
		_ = s.setLocked(StageStatus{Phase: "failed", Version: s.status.Version, Failure: "verify"})
		return nil, Asset{}, nil, err
	}
	return file, asset, signed, nil
}
