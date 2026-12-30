package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"centauri3d/internal/updates"
)

func (a *app) updatePreflight(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	if !adminForm(w, r) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
		fail(w, http.StatusForbidden, "Ugyldig skjemaøkt")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	data := adminData{CSRF: session.CSRF, ShowUpdates: true}
	if err := a.checkStagedUpdate(ctx); err != nil {
		data.UpdatePreflightError = err.Error()
	} else {
		data.UpdatePreflight = "Skriverne var ledige ved kontrollen. APT simulerte en oppgradering av bare Centauri3D."
	}
	data.UpdateStage = a.stageStatus()
	a.renderAdmin(w, r, data, http.StatusOK)
}

func (a *app) checkStagedUpdate(ctx context.Context) error {
	if a.updateStage == nil {
		return updates.ErrStageUnavailable
	}
	pkg, asset, err := a.updateStage.OpenReadyPackage()
	if err != nil {
		return updates.ErrStageUnavailable
	}
	defer pkg.Close()
	if !a.printersIdle(ctx, false) {
		return errors.New("Vent til alle skriverne er tilkoblet og ledige før du sjekker installasjonen.")
	}
	installed, err := exec.CommandContext(ctx, "/usr/bin/dpkg-query", "-W", "-f=${Version}", "centauri3d").Output()
	if err != nil {
		return errors.New("Fant ikke den installerte Centauri3D-pakken i Debian.")
	}
	if exec.CommandContext(ctx, "/usr/bin/dpkg", "--compare-versions", strings.TrimSpace(string(installed)), "lt", asset.Version).Run() != nil {
		return errors.New("Den klargjorte pakken er ikke nyere enn pakken som er installert.")
	}
	dir, err := os.MkdirTemp("", "centauri3d-update-check-")
	if err != nil {
		return errors.New("Kunne ikke opprette en midlertidig mappe på serveren.")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "centauri3d.deb")
	copyFile, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("Kunne ikke lagre pakken for APT-kontrollen.")
	}
	_, copyErr := io.Copy(copyFile, pkg)
	if closeErr := copyFile.Close(); copyErr != nil || closeErr != nil {
		return errors.New("Kunne ikke lagre pakken for APT-kontrollen.")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/apt-get", "--simulate", "--no-remove", "install", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	plan, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New("APT kunne ikke simulere installasjonen. Sjekk pakkeavhengighetene på serveren.")
	}
	return verifyUpdatePlan(string(plan), asset.Version, runtime.GOARCH)
}

func verifyUpdatePlan(plan, version, architecture string) error {
	installs := 0
	for _, line := range strings.Split(plan, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[1]
		ownPackage := name == "centauri3d" || name == "centauri3d:"+architecture
		switch fields[0] {
		case "Inst":
			_, target, ok := strings.Cut(line, "(")
			if !ownPackage || !ok || !strings.HasPrefix(target, version+" ") {
				return errors.New("APT foreslår en annen pakkeendring enn den verifiserte Centauri3D-oppgraderingen.")
			}
			installs++
		case "Conf":
			if !ownPackage {
				return errors.New("APT må konfigurere en annen pakke før Centauri3D kan oppgraderes.")
			}
		case "Remv", "Purg":
			return errors.New("APT foreslår å fjerne en pakke.")
		}
	}
	if installs != 1 {
		return errors.New("APT foreslår ingen entydig Centauri3D-oppgradering.")
	}
	return nil
}
