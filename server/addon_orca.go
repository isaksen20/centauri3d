package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const orcaAddonVersion = "2.5.4"
const orcaAddonDir = "/opt/centauri3d-orca"

var orcaReleaseVersion = regexp.MustCompile(`(?i)OrcaSlicer[^\r\n]*?([0-9]+\.[0-9]+\.[0-9]+)`)
var plainVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func managedOrcaVersion(ctx context.Context) string {
	engine := filepath.Join(orcaAddonDir, "AppRun")
	if info, err := os.Stat(engine); err != nil || info.Mode().Perm()&0111 == 0 {
		return ""
	}
	if data, err := os.ReadFile(filepath.Join(orcaAddonDir, ".centauri3d-version")); err == nil {
		if version := strings.TrimSpace(string(data)); plainVersion.MatchString(version) {
			return version
		}
	}
	if os.Geteuid() == 0 {
		// Verify the version as the account that ordinarily runs Orca.
		probe, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		out, err := addonCommand(probe, "/usr/sbin/runuser", "-u", "centauri3d", "--",
			"/usr/bin/centauri3d", "orca-addon-version").Output()
		if err == nil && plainVersion.MatchString(strings.TrimSpace(string(out))) {
			return strings.TrimSpace(string(out))
		}
		return ""
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	work, err := os.MkdirTemp("", "centauri3d-orca-version-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(work)
	message, _ := runOrca(probe, engine, work, "--version")
	if match := orcaReleaseVersion.FindStringSubmatch(message); len(match) == 2 {
		return match[1]
	}
	return ""
}

func installManagedOrca(ctx context.Context) error {
	suffix := ""
	digest := "aea86c5739040cec064a9e39b60ed3ac2eaa9e8955d2f5a72a2dc021cb91f594"
	switch runtime.GOARCH {
	case "arm64":
		suffix = "_aarch64"
		digest = "e776090e702561546c2efb37f87de89622e966005c461285238417a09b072ec1"
	case "amd64":
	default:
		return errors.New("OrcaSlicer-pakken støtter ikke denne arkitekturen")
	}
	root, err := os.MkdirTemp("/opt", ".centauri3d-orca-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	work := filepath.Join(root, "extract")
	if err := os.Mkdir(work, 0700); err != nil {
		return err
	}
	if err := os.Chmod(root, 0755); err != nil {
		return err
	}
	account, err := user.Lookup("centauri3d")
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(account.Uid)
	gid, _ := strconv.Atoi(account.Gid)
	if err := os.Chown(work, uid, gid); err != nil {
		return err
	}
	asset := "OrcaSlicer_Linux_AppImage_Ubuntu2404" + suffix + "_V" + orcaAddonVersion + ".AppImage"
	url := "https://github.com/OrcaSlicer/OrcaSlicer/releases/download/v" + orcaAddonVersion + "/" + asset
	image := filepath.Join(root, "orca.AppImage")
	cmd := addonCommand(ctx, "/usr/bin/curl", "--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--proto-redir", "=https",
		"--max-time", "300", "--max-filesize", "1073741824", "--output", image, url)
	if err := cmd.Run(); err != nil {
		return errors.New("Kunne ikke laste ned den godkjente OrcaSlicer-utgaven")
	}
	file, err := os.Open(image)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	err = errors.Join(err, file.Close())
	if err != nil || hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("OrcaSlicer-utgaven samsvarer ikke med den godkjente sjekksummen")
	}
	if err := os.Chmod(image, 0755); err != nil {
		return err
	}
	extract := exec.CommandContext(ctx, "/usr/sbin/runuser", "-u", "centauri3d", "--", image, "--appimage-extract")
	extract.Dir = work
	if err := extract.Run(); err != nil {
		return errors.New("Kunne ikke pakke ut OrcaSlicer")
	}
	staging := filepath.Join(root, "new")
	if err := os.Mkdir(staging, 0755); err != nil {
		return err
	}
	if err := addonCommand(ctx, "/usr/bin/cp", "-a", "--no-preserve=ownership", filepath.Join(work, "squashfs-root")+"/.", staging).Run(); err != nil {
		return errors.New("Kunne ikke klargjøre OrcaSlicer for aktivering")
	}
	appRun, err := os.Stat(filepath.Join(staging, "AppRun"))
	if err != nil || appRun.Mode().Perm()&0111 == 0 {
		return errors.New("OrcaSlicer-pakken mangler et kjørbart AppRun")
	}
	if err := os.WriteFile(filepath.Join(staging, ".centauri3d-version"), []byte(orcaAddonVersion+"\n"), 0644); err != nil {
		return err
	}
	old := filepath.Join(root, "previous")
	if err := os.Rename(orcaAddonDir, old); err != nil {
		return err
	}
	if err := os.Rename(staging, orcaAddonDir); err != nil {
		if restoreErr := os.Rename(old, orcaAddonDir); restoreErr != nil {
			// Keep the old copy if activation and restoration both fail.
			_ = os.Rename(root, orcaAddonDir+".recovery")
		}
		return err
	}
	return nil
}
