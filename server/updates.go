package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"centauri3d/internal/updates"
)

var version = "0.3.7-1"

func (a *app) serverUpdate(w http.ResponseWriter, r *http.Request) {
	result, err := a.updates.Check(r.Context(), "server_"+runtime.GOARCH, version, false)
	stage := a.stageStatus()
	installation := installState(updateAgentState)
	if err != nil {
		if stage.Phase == "idle" && installation.Phase == "" {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	jsonReply(w, http.StatusOK, struct {
		updates.Status
		Stage      updates.StageStatus `json:"stage"`
		Install    installStatus       `json:"install"`
		CanStage   bool                `json:"can_stage"`
		CanInstall bool                `json:"can_install"`
		Platform   updatePlatform      `json:"platform"`
	}{result, stage, installation, a.updateStage != nil, installerAvailable(), currentUpdatePlatform()})
}

type updatePlatform struct {
	Architecture string `json:"architecture"`
	Linux        string `json:"linux,omitempty"`
}

func currentUpdatePlatform() updatePlatform {
	p := updatePlatform{Architecture: runtime.GOARCH}
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return p
	}
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			if quoted, err := strconv.Unquote(value); err == nil {
				value = quoted
			}
			p.Linux = strings.Trim(value, "'\"")
			break
		}
	}
	return p
}

func (a *app) serverUpdateAction(w http.ResponseWriter, r *http.Request) {
	var action struct{ Action, Version, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&action); err != nil {
		fail(w, http.StatusBadRequest, "Ugyldig oppdateringsforespørsel")
		return
	}
	if action.Action != "stage" && action.Action != "install" && action.Action != "activate" {
		fail(w, http.StatusBadRequest, "Ukjent oppdateringshandling")
		return
	}
	user, ok := a.checkMaintenancePassword(w, r, action.Password)
	if !ok {
		return
	}
	if action.Action == "stage" {
		if !a.beginUpdateStage(w) {
			return
		}
	} else if err := a.performUpdate(r.Context(), action.Action, action.Version, user); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	jsonReply(w, http.StatusAccepted, map[string]string{"action": action.Action})
}

func (a *app) showUpdates(w http.ResponseWriter, r *http.Request) {
	if key, s := a.adminSession(r); key != "" {
		result, err := a.updates.Check(r.Context(), "server_"+runtime.GOARCH, version, true)
		data := adminData{CSRF: s.CSRF, ShowUpdates: true, Update: result, UpdateStage: a.stageStatus()}
		if err != nil {
			data.UpdateError = err.Error()
		}
		a.renderAdmin(w, r, data, http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (a *app) stageStatus() updates.StageStatus {
	if a.updateStage == nil {
		return updates.StageStatus{Phase: "idle"}
	}
	return a.updateStage.Status()
}

func (a *app) startUpdateStage(w http.ResponseWriter, r *http.Request) {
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
	if a.beginUpdateStage(w) {
		http.Redirect(w, r, "/admin/updates#updates", http.StatusSeeOther)
	}
}

func (a *app) beginUpdateStage(w http.ResponseWriter) bool {
	if a.updateStage == nil {
		fail(w, http.StatusServiceUnavailable, "Oppdateringslageret er utilgjengelig")
		return false
	}
	if !a.maintenanceRequest(w) {
		return false
	}
	defer a.maintenance.leave()
	if err := a.updateStage.Start(); err != nil && !errors.Is(err, updates.ErrStageBusy) {
		fail(w, http.StatusInternalServerError, "Kunne ikke klargjøre oppdateringslageret")
		return false
	}
	return true
}

func (a *app) showUpdateStage(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	stage := a.stageStatus()
	jsonReply(w, http.StatusOK, struct {
		updates.StageStatus
		Install installStatus `json:"install"`
	}{stage, installState(updateAgentState)})
}

func (a *app) downloadStagedUpdate(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	if a.updateStage == nil {
		fail(w, http.StatusNotFound, "Ingen verifisert serverpakke er klar")
		return
	}
	file, asset, err := a.updateStage.OpenReadyPackage()
	if err != nil {
		fail(w, http.StatusConflict, "Kunne ikke verifisere en klargjort pakke. Prøv å klargjøre pakken på nytt.")
		return
	}
	defer file.Close()
	serveUpdatePackage(w, r, asset, file)
}

func (a *app) downloadUpdate(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	select {
	case a.uploads <- struct{}{}:
		defer func() { <-a.uploads }()
	default:
		http.Error(w, "Vent til en annen overføring er ferdig.", http.StatusTooManyRequests)
		return
	}
	result, err := a.updates.Check(r.Context(), "server_"+runtime.GOARCH, version, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if !result.Available {
		http.Redirect(w, r, "/admin/updates#updates", http.StatusSeeOther)
		return
	}
	file, err := os.CreateTemp("", "centauri3d-release-*.deb")
	if err != nil {
		http.Error(w, "Kunne ikke opprette en midlertidig fil.", http.StatusInternalServerError)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := updates.Download(r.Context(), result.Latest, file); err != nil {
		http.Error(w, fmt.Sprintf("Nedlastingen mislyktes. %s", err), http.StatusBadGateway)
		return
	}
	serveUpdatePackage(w, r, result.Latest, file)
}

func serveUpdatePackage(w http.ResponseWriter, r *http.Request, asset updates.Asset, file *os.File) {
	w.Header().Set("Content-Type", "application/vnd.debian.binary-package")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": asset.File}))
	http.ServeContent(w, r, asset.File, time.Time{}, file)
}

func verifyLocalServerUpdate(manifestPath, packagePath string) error {
	manifest, err := os.Open(manifestPath)
	if err != nil {
		return err
	}
	defer manifest.Close()
	pkg, err := os.Open(packagePath)
	if err != nil {
		return err
	}
	defer pkg.Close()
	status, err := updates.VerifyServerPackage(manifest, pkg, "server_"+runtime.GOARCH, version)
	if err != nil {
		return err
	}
	if filepath.Base(packagePath) != status.Latest.File {
		return errors.New("Pakken har feil filnavn")
	}
	if !status.Available {
		return errors.New("Pakken er ikke nyere enn denne serveren")
	}
	fmt.Printf("Signatur og pakke verifisert for Centauri3D %s (%s).\n", status.Latest.Version, runtime.GOARCH)
	return nil
}
