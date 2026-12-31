package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

const powerSocket = "/run/centauri3d-host-power.sock"

type maintenanceGate struct {
	mu      sync.Mutex
	active  int
	stopped bool
	last    time.Time
}

func (g *maintenanceGate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return false
	}
	g.active++
	return true
}

func (g *maintenanceGate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	g.last = time.Now()
}

func (g *maintenanceGate) arm() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.active != 0 || time.Since(g.last) < 3*time.Second {
		return false
	}
	g.stopped = true
	return true
}

func (g *maintenanceGate) disarm() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopped = false
}

func (a *app) maintenanceRequest(w http.ResponseWriter) bool {
	if !a.maintenance.enter() {
		fail(w, http.StatusConflict, "Serveren er i vedlikehold. Vent til handlingen eller terminaløkten er avsluttet.")
		return false
	}
	if installState(updateAgentState).BlocksWork() {
		a.maintenance.leave()
		fail(w, http.StatusConflict, "Fullfør serveroppdateringen før du starter en ny skriverhandling.")
		return false
	}
	return true
}

func (a *app) guardPrinterMutation(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		next(w, r)
	}
}

func allowSafetyAction(body []byte) bool {
	var action map[string]any
	if json.Unmarshal(body, &action) != nil {
		return false
	}
	command, _ := action["command"].(string)
	return command == "emergency" || command == "cancel" || command == "pause"
}

func powerAvailable() bool {
	info, err := os.Stat(powerSocket)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

// queueHostPower returns whether the gate must be kept up if the reply was lost.
func queueHostPower(ctx context.Context, socket, action string) (bool, error) {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := io.WriteString(conn, action+"\n"); err != nil {
		return true, err
	}
	if err := conn.(*net.UnixConn).CloseWrite(); err != nil {
		return true, err
	}
	line, err := bufio.NewReader(io.LimitReader(conn, 32)).ReadString('\n')
	if err != nil {
		return true, err
	}
	if line == "DENIED\n" {
		return false, errors.New("Systemtjenesten avviste strømhandlingen")
	}
	if line != "OK\n" {
		return true, errors.New("Systemtjenesten ga et ukjent svar")
	}
	return true, nil
}

func (a *app) hostPower(w http.ResponseWriter, r *http.Request) {
	if !a.controlMutation(w, r) || !adminForm(w, r) {
		return
	}
	action := r.PostForm.Get("action")
	if !hostPowerAction(action) {
		fail(w, http.StatusBadRequest, "Velg omstart eller avslutning.")
		return
	}
	user, ok := a.maintenancePassword(w, r)
	if !ok {
		return
	}
	a.performHostPower(w, r, action, user)
}

func hostPowerAction(action string) bool {
	return action == "reboot" || action == "shutdown"
}

func (a *app) administratorName() string {
	a.credentialMu.RLock()
	defer a.credentialMu.RUnlock()
	return a.credentials.User
}

func (a *app) maintenancePassword(w http.ResponseWriter, r *http.Request) (string, bool) {
	return a.checkMaintenancePassword(w, r, r.PostForm.Get("password"))
}

func (a *app) checkMaintenancePassword(w http.ResponseWriter, r *http.Request, password string) (string, bool) {
	if !a.allowed(r) {
		fail(w, http.StatusTooManyRequests, "For mange forsøk. Prøv igjen om ett minutt.")
		return "", false
	}
	a.credentialMu.RLock()
	user := a.credentials.User
	valid := !a.credentials.Setup && len(password) <= 256 && validCredentials(a.credentials, user, password)
	a.credentialMu.RUnlock()
	if !valid {
		fail(w, http.StatusForbidden, "Feil administratorpassord.")
		return "", false
	}
	return user, true
}

func (a *app) performHostPower(w http.ResponseWriter, r *http.Request, action, actor string) {
	if !powerAvailable() {
		fail(w, http.StatusServiceUnavailable, "Strømstyring er ikke aktivert på denne serveren.")
		return
	}
	if !a.maintenance.arm() {
		fail(w, http.StatusConflict, "Vent til pågående skriverhandlinger og filoverføringer er ferdige.")
		return
	}
	keepGate := false
	defer func() {
		if keepGate {
			time.AfterFunc(60*time.Second, a.maintenance.disarm)
		} else {
			a.maintenance.disarm()
		}
	}()
	stage := a.stageStatus()
	if installState(updateAgentState).BlocksWork() {
		fail(w, http.StatusConflict, "Fullfør serveroppdateringen før du starter verten på nytt eller slår den av.")
		return
	}
	if stage.Phase == "checking" || stage.Phase == "downloading" {
		fail(w, http.StatusConflict, "Vent til oppdateringspakken er ferdig klargjort.")
		return
	}
	if a.slicer != nil {
		a.slicer.mu.Lock()
		busy := a.slicer.runningPrinter != ""
		a.slicer.mu.Unlock()
		if busy {
			fail(w, http.StatusConflict, "Vent til sliceren er ferdig.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if !a.printersIdle(ctx, false) {
		fail(w, http.StatusConflict, "Alle tilkoblede skrivere må svare med ledig status.")
		return
	}
	var err error
	keepGate, err = queueHostPower(ctx, powerSocket, action)
	if err != nil {
		log.Printf("Kunne ikke bekrefte strømhandling %s for %q: %v", action, actor, err)
		fail(w, http.StatusServiceUnavailable, "Serveren kunne ikke bekrefte strømhandlingen.")
		return
	}
	log.Printf("%q ba om strømhandling %s for verten", actor, action)
	jsonReply(w, http.StatusAccepted, map[string]string{"action": action})
}
