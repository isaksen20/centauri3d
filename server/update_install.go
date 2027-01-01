package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"centauri3d/internal/updates"
)

func installerAvailable() bool {
	info, err := os.Stat(updateAgentSocket)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

func sendAgentRequest(ctx context.Context, socket string, request agentRequest, pkg io.Reader) error {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return errors.New("Fikk ikke kontakt med oppdateringsagenten")
	}
	defer conn.Close()
	timeout := 45 * time.Second
	if request.Action == "install-addon" {
		timeout = 9 * time.Minute
	} else if request.Action == "refresh-addon-index" {
		timeout = 3 * time.Minute
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return errors.New("Kunne ikke sende oppdateringsforespørselen")
	}
	if pkg != nil {
		if _, err := io.CopyN(conn, pkg, request.Size); err != nil {
			return errors.New("Kunne ikke sende den klargjorte pakken")
		}
	}
	_ = conn.(*net.UnixConn).CloseWrite()
	var reply agentReply
	if err := json.NewDecoder(io.LimitReader(conn, 4096)).Decode(&reply); err != nil {
		return errors.New("Oppdateringsagenten svarte ikke. Sjekk oppdateringsstatus.")
	}
	if !reply.OK {
		return errors.New(reply.Error)
	}
	return nil
}

func confirmPendingVersion(ctx context.Context) {
	state := installState(updateAgentState)
	if state.Phase != "restart_required" || state.Version != version || !installerAvailable() {
		return
	}
	if err := sendAgentRequest(ctx, updateAgentSocket, agentRequest{Action: "confirm-running", Version: version}, nil); err != nil {
		log.Printf("Oppstartskontroll etter separat omstart: %v", err)
	}
}

type updateWaiting string

func (e updateWaiting) Error() string { return string(e) }

func (a *app) performUpdate(ctx context.Context, action, target, actor string) error {
	if action == "install" && a.autoUpdate.status().Active() {
		return errors.New("Serveren har allerede en automatisk installasjon i kø")
	}
	if action == "apt-upgrade" {
		target = "apt"
	}
	return a.performUpdateOnHost(ctx, action, target, actor, nil)
}

func (a *app) performUpdateOnHost(ctx context.Context, action, target, actor string, beforeSend func() error) error {
	if !installerAvailable() {
		return errors.New("Oppdateringsagenten er ikke aktivert på serveren")
	}
	if !a.maintenance.arm() {
		return updateWaiting("Vent til skriverhandlinger og overføringer er ferdige")
	}
	defer a.maintenance.disarm()

	state := installState(updateAgentState)
	if (action == "install" || action == "apt-upgrade") && state.BlocksWork() {
		return errors.New("Fullfør den pågående oppdateringen først")
	}
	if action == "apt-upgrade" {
		if !aptUpgradeConfigured() {
			return errors.New("Legg til den signerte Centauri3D-kilden og arkivnøkkelen på serveren først")
		}
		if a.autoUpdate.status().Active() {
			return errors.New("Serveren har allerede en automatisk installasjon i kø")
		}
	}
	if action == "activate" && (state.Phase != "restart_required" || state.Version != target) {
		return errors.New("Ingen tilsvarende oppdatering venter på aktivering")
	}
	if a.slicer != nil {
		a.slicer.mu.Lock()
		busy := a.slicer.runningPrinter != ""
		a.slicer.mu.Unlock()
		if busy {
			return updateWaiting("Vent til sliceren er ferdig")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if !a.printersIdle(ctx, false) {
		return updateWaiting("Alle skrivere må svare med ledig status")
	}
	request := agentRequest{Action: action, Version: target}
	var pkg *os.File
	if action == "install" {
		if a.updateStage == nil {
			return updates.ErrStageUnavailable
		}
		var asset updates.Asset
		var err error
		pkg, asset, request.Manifest, err = a.updateStage.OpenReadyRelease()
		if err != nil {
			return updates.ErrStageUnavailable
		}
		defer pkg.Close()
		if target != asset.Version {
			return errors.New("Den klargjorte versjonen har endret seg. Last siden på nytt.")
		}
		request.Size = asset.Size
	}
	var content io.Reader
	if pkg != nil {
		content = pkg
	}
	if beforeSend != nil {
		if err := beforeSend(); err != nil {
			return err
		}
	}
	if err := sendAgentRequest(ctx, updateAgentSocket, request, content); err != nil {
		return err
	}
	log.Printf("%q ba om %s av Centauri3D %s", actor, action, target)
	return nil
}

func (a *app) adminInstallUpdate(w http.ResponseWriter, r *http.Request) {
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
	action := r.PostForm.Get("action")
	if action != "start" && action != "install" && action != "activate" && action != "apt-upgrade" {
		fail(w, http.StatusBadRequest, "Velg installasjon eller aktivering.")
		return
	}
	user := a.administratorName()
	target := r.PostForm.Get("version")
	var err error
	if action == "start" {
		err = a.queueAutoUpdate(target, user)
	} else {
		err = a.performUpdate(r.Context(), action, target, user)
	}
	if err != nil {
		data := adminData{CSRF: session.CSRF, ShowUpdates: true, UpdatePreflightError: err.Error(), UpdateStage: a.stageStatus()}
		a.renderAdmin(w, r, data, http.StatusConflict)
		return
	}
	http.Redirect(w, r, "/admin/updates#updates", http.StatusSeeOther)
}
