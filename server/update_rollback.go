package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"

	"centauri3d/internal/updates"
)

var retainedVersion = regexp.MustCompile(`^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}-[0-9]{1,8}$`)

const retainedPackageName = "centauri3d.deb"
const retainedManifestName = "release-signed.json"

func verifyUpdatePackageFields(ctx context.Context, path, version string) error {
	info, err := exec.CommandContext(ctx, "/usr/bin/dpkg-deb", "--showformat=${Package} ${Version} ${Architecture}", "--show", path).Output()
	if err != nil || string(info) != "centauri3d "+version+" "+runtime.GOARCH {
		return errors.New("Pakkens Debian-metadata samsvarer ikke med utgivelsen")
	}
	return nil
}

func verifyRetainedPackage(ctx context.Context, dir, version string) error {
	manifest, err := os.Open(filepath.Join(dir, retainedManifestName))
	if err != nil {
		return err
	}
	defer manifest.Close()
	path := filepath.Join(dir, retainedPackageName)
	pkg, err := os.Open(path)
	if err != nil {
		return err
	}
	defer pkg.Close()
	release, err := updates.VerifyServerPackage(manifest, pkg, "server_"+runtime.GOARCH, version)
	if err != nil || release.Latest.Version != version {
		return errors.New("Den lagrede pakken samsvarer ikke med den signerte versjonen")
	}
	return verifyUpdatePackageFields(ctx, path, version)
}

func retainUpdatePackage(ctx context.Context, cache, version string, manifest []byte, write func(*os.File) error) error {
	dir := filepath.Join(cache, version)
	if verifyRetainedPackage(ctx, dir, version) == nil {
		return nil
	}
	tmp, err := os.MkdirTemp(cache, ".package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := writeRetainedFile(filepath.Join(tmp, retainedManifestName), func(out *os.File) error {
		_, err := io.Copy(out, bytes.NewReader(manifest))
		return err
	}); err != nil {
		return err
	}
	if err := writeRetainedFile(filepath.Join(tmp, retainedPackageName), write); err != nil {
		return err
	}
	if err := verifyRetainedPackage(ctx, tmp, version); err != nil {
		return err
	}
	if err := syncUpdateDirectory(tmp); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	return syncUpdateDirectory(cache)
}

func writeRetainedFile(path string, write func(*os.File) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = write(f); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func (systemUpdateHost) retain(ctx context.Context, state, current, target, source string, signed []byte) error {
	if !retainedVersion.MatchString(current) || !retainedVersion.MatchString(target) {
		return errors.New("Tilbakeføring krever en signert stabil serverpakke")
	}
	cache := filepath.Join(state, "packages")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	if verifyRetainedPackage(ctx, filepath.Join(cache, current), current) != nil {
		asset, manifest, err := updates.SignedServerRelease(ctx, "server_"+runtime.GOARCH, current)
		if err != nil {
			return err
		}
		if err := retainUpdatePackage(ctx, cache, current, manifest, func(out *os.File) error {
			return updates.Download(ctx, asset, out)
		}); err != nil {
			return err
		}
	}
	if err := retainUpdatePackage(ctx, cache, target, signed, func(out *os.File) error {
		in, err := os.Open(source)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(out, in)
		return err
	}); err != nil {
		return err
	}
	entries, err := os.ReadDir(cache)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name != current && name != target && retainedVersion.MatchString(name) {
			if err := os.RemoveAll(filepath.Join(cache, name)); err != nil {
				return err
			}
		}
	}
	return syncUpdateDirectory(cache)
}

func (host systemUpdateHost) rollback(ctx context.Context, state, target, previous string) error {
	if !retainedVersion.MatchString(previous) || previous == target ||
		exec.CommandContext(ctx, "/usr/bin/dpkg", "--compare-versions", previous, "lt", target).Run() != nil {
		return errors.New("Versjonen for tilbakeføring er ugyldig")
	}
	dir := filepath.Join(state, "packages", previous)
	if err := verifyRetainedPackage(ctx, dir, previous); err != nil {
		return err
	}
	if current, err := host.current(ctx); err != nil || current != target {
		return errors.New("Den installerte pakken er endret siden aktiveringen startet")
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "stop", "centauri3d.service").CombinedOutput(); err != nil {
		return fmt.Errorf("Kunne ikke stoppe Centauri3D: %w: %s", err, out)
	}
	if err := installUpdatePackage(ctx, "--force-downgrade", filepath.Join(dir, retainedPackageName)); err != nil {
		return err
	}
	if current, err := host.current(ctx); err != nil || current != previous {
		return errors.New("Debian bekreftet ikke den forrige pakken")
	}
	_ = exec.CommandContext(ctx, "/usr/bin/systemctl", "reset-failed", "centauri3d.service").Run()
	return host.activate(ctx, previous)
}
