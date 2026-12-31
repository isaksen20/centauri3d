package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/updates"
)

type addonPackage struct {
	id, name, apt string
}

var managedAddons = []addonPackage{
	{"octoprint", "OctoPrint", "centauri3d-usb"},
	{"bubblewrap", "Bubblewrap", "bubblewrap"},
	{"orca", "OrcaSlicer", "orca-slicer"},
	{"ustreamer", "µStreamer", "ustreamer"},
}

func managedAddon(id string) (addonPackage, bool) {
	for _, addon := range managedAddons {
		if id == addon.id {
			return addon, true
		}
	}
	return addonPackage{}, false
}

type addonInstaller struct {
	mu        sync.Mutex
	expiry    time.Time
	nextIndex time.Time
	report    []bridge.AddonUpdate
	active    string
	jobs      map[string]bridge.AddonUpdate
}

func addonCommand(ctx context.Context, command string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	return cmd
}

func aptAddonStatus(ctx context.Context, addon addonPackage) bridge.AddonUpdate {
	row := bridge.AddonUpdate{ID: addon.id, Name: addon.name}
	output, err := addonCommand(ctx, "/usr/bin/apt-cache", "policy", addon.apt).Output()
	if err != nil {
		return row
	}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Installed: "):
			row.Installed = strings.TrimPrefix(line, "Installed: ")
		case strings.HasPrefix(line, "Candidate: "):
			row.Available = strings.TrimPrefix(line, "Candidate: ")
		}
	}
	if row.Installed == "(none)" {
		row.Installed = ""
	}
	if !packageNewer(ctx, row.Available, row.Installed) {
		row.Available = ""
	}
	return row
}

func packageNewer(ctx context.Context, candidate, installed string) bool {
	if candidate == "" || candidate == "(none)" || installed == "" || candidate == installed ||
		strings.HasPrefix(candidate, "-") || strings.HasPrefix(installed, "-") {
		return false
	}
	return addonCommand(ctx, "/usr/bin/dpkg", "--compare-versions", candidate, "gt", installed).Run() == nil
}

func availableAddon(ctx context.Context, addon addonPackage, checker *updates.Checker) (bridge.AddonUpdate, []byte) {
	row := aptAddonStatus(ctx, addon)
	switch addon.id {
	case "octoprint":
		if row.Installed != "" && checker != nil {
			update, manifest, _ := checker.CheckSigned(ctx, "usb_"+runtime.GOARCH, row.Installed)
			if update.Available && (row.Available == "" || packageNewer(ctx, update.Latest.Version, row.Available)) {
				row.Available = update.Latest.Version
				return row, manifest
			}
		}
	case "orca":
		if row.Installed == "" {
			row.Installed = managedOrcaVersion(ctx)
			if packageNewer(ctx, orcaAddonVersion, row.Installed) {
				row.Available = orcaAddonVersion
			}
		}
	}
	return row, nil
}

func (a *app) ownAddonUpdates(ctx context.Context, canUpdate bool) []bridge.AddonUpdate {
	a.addonUpdates.mu.Lock()
	defer a.addonUpdates.mu.Unlock()
	if time.Now().After(a.addonUpdates.expiry) {
		rows := make([]bridge.AddonUpdate, 0, len(managedAddons))
		for _, addon := range managedAddons {
			row, _ := availableAddon(ctx, addon, &a.updates)
			if row.Installed != "" {
				rows = append(rows, row)
			}
		}
		if ctx.Err() == nil {
			a.addonUpdates.report = rows
			a.addonUpdates.expiry = time.Now().Add(time.Minute)
		}
	}
	if len(a.addonUpdates.report) != 0 && a.serverContext != nil && installerAvailable() &&
		a.addonUpdates.active == "" && time.Now().After(a.addonUpdates.nextIndex) {
		a.addonUpdates.nextIndex = time.Now().Add(6 * time.Hour)
		go a.refreshAddonIndex()
	}
	rows := append([]bridge.AddonUpdate{}, a.addonUpdates.report...)
	for i := range rows {
		job := a.addonUpdates.jobs[rows[i].ID]
		rows[i].Phase, rows[i].Message = job.Phase, job.Message
		rows[i].CanUpdate = canUpdate && installerAvailable() && a.addonUpdates.active == ""
	}
	return rows
}

func (a *app) refreshAddonIndex() {
	ctx, cancel := context.WithTimeout(a.serverContext, 3*time.Minute)
	defer cancel()
	if err := sendAgentRequest(ctx, updateAgentSocket, agentRequest{Action: "refresh-addon-index", Version: "apt"}, nil); err != nil {
		log.Printf("Kunne ikke oppdatere pakkelisten for tillegg: %v", err)
		a.addonUpdates.mu.Lock()
		a.addonUpdates.nextIndex = time.Now().Add(15 * time.Minute)
		a.addonUpdates.mu.Unlock()
		return
	}
	a.addonUpdates.mu.Lock()
	a.addonUpdates.expiry = time.Time{}
	a.addonUpdates.mu.Unlock()
}

func (a *app) allAddonUpdates(ctx context.Context) []bridge.AddonUpdate {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	nodes := a.nodeUpdateRows()
	replies := make(chan []bridge.AddonUpdate, len(nodes))
	for _, node := range nodes {
		go func() {
			rows, _ := a.hub.NodeAddonUpdates(ctx, node.ID, "")
			for i := range rows {
				rows[i].Node, rows[i].Host = node.ID, node.Name
			}
			replies <- rows
		}()
	}
	result := a.ownAddonUpdates(ctx, true)
	for range nodes {
		result = append(result, <-replies...)
	}
	return result
}

func (a *app) requestAddonUpdate(id, node string, r *http.Request) error {
	if node != "" {
		_, err := a.hub.NodeAddonUpdates(r.Context(), node, id)
		return err
	}
	return a.queueAddonUpdate(id)
}

func (a *app) queueAddonUpdate(id string) error {
	if _, known := managedAddon(id); !known || !installerAvailable() {
		return errors.New("Tillegget kan ikke oppdateres på denne serveren")
	}
	a.addonUpdates.mu.Lock()
	defer a.addonUpdates.mu.Unlock()
	if a.addonUpdates.active != "" {
		return errors.New("Vent til den pågående oppdateringen av et tillegg er ferdig")
	}
	available := false
	for _, row := range a.addonUpdates.report {
		if row.ID == id && row.Available != "" {
			available = true
		}
	}
	if !available {
		return errors.New("Fant ingen tilgjengelig oppdatering for tillegget")
	}
	a.addonUpdates.active = id
	if a.addonUpdates.jobs == nil {
		a.addonUpdates.jobs = make(map[string]bridge.AddonUpdate)
	}
	a.addonUpdates.jobs[id] = bridge.AddonUpdate{Phase: "waiting"}
	go a.updateAddon(id)
	return nil
}

func (a *app) updateAddon(id string) {
	phase, err := "complete", a.performAddonUpdate(id)
	var message string
	if err != nil {
		phase, message = "failed", err.Error()
		log.Printf("Oppdatering av tillegg %s: %v", id, err)
	}
	a.addonUpdates.mu.Lock()
	a.addonUpdates.active = ""
	a.addonUpdates.jobs[id] = bridge.AddonUpdate{Phase: phase, Message: message}
	a.addonUpdates.expiry = time.Time{}
	a.addonUpdates.mu.Unlock()
}

func (a *app) performAddonUpdate(id string) error {
	ctx, cancel := context.WithTimeout(a.serverContext, 30*time.Minute)
	defer cancel()
	for {
		if !a.autoUpdate.status().Active() && !installState(updateAgentState).BlocksWork() && a.maintenance.arm() {
			slicing := false
			if a.slicer != nil {
				a.slicer.mu.Lock()
				slicing = a.slicer.runningPrinter != ""
				a.slicer.mu.Unlock()
			}
			if !slicing && a.printersIdle(ctx, true) {
				defer a.maintenance.disarm()
				break
			}
			a.maintenance.disarm()
		}
		select {
		case <-ctx.Done():
			return errors.New("Fant ikke et ledig tidspunkt for oppdatering")
		case <-time.After(5 * time.Second):
		}
	}
	a.addonUpdates.mu.Lock()
	a.addonUpdates.jobs[id] = bridge.AddonUpdate{Phase: "installing"}
	a.addonUpdates.mu.Unlock()
	addon, _ := managedAddon(id)
	state, manifest := availableAddon(ctx, addon, &a.updates)
	if state.Available == "" {
		return nil
	}
	return sendAgentRequest(ctx, updateAgentSocket, agentRequest{Action: "install-addon", Version: id, Manifest: manifest}, nil)
}

func (a *app) addonUpdatesAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		jsonReply(w, http.StatusOK, a.allAddonUpdates(r.Context()))
		return
	}
	var payload struct{ Addon, Node, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
		fail(w, http.StatusBadRequest, "Ugyldig oppdateringsforespørsel")
		return
	}
	if _, ok := managedAddon(payload.Addon); !ok {
		fail(w, http.StatusBadRequest, "Ukjent tillegg")
		return
	}
	if _, ok := a.checkMaintenancePassword(w, r, payload.Password); !ok {
		return
	}
	if err := a.requestAddonUpdate(payload.Addon, payload.Node, r); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	jsonReply(w, http.StatusAccepted, map[string]string{"phase": "waiting"})
}

func (a *app) nodeAddonUpdates(w http.ResponseWriter, r *http.Request, canInstall bool) {
	switch r.Method {
	case http.MethodGet:
		jsonReply(w, http.StatusOK, a.ownAddonUpdates(r.Context(), canInstall))
	case http.MethodPost:
		if !canInstall {
			fail(w, http.StatusForbidden, "Hovedserveren mangler installasjonstilgang på noden")
			return
		}
		if err := a.queueAddonUpdate(r.URL.Query().Get("addon")); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		jsonReply(w, http.StatusAccepted, a.ownAddonUpdates(r.Context(), true))
	default:
		http.NotFound(w, r)
	}
}

func installAddon(ctx context.Context, dir, id string, manifest []byte) error {
	addon, ok := managedAddon(id)
	if !ok {
		return errors.New("Ukjent tillegg")
	}
	if id == "octoprint" && len(manifest) > 0 {
		return installSignedUSBAddon(ctx, dir, addon, manifest)
	}
	row := aptAddonStatus(ctx, addon)
	if id == "orca" && row.Installed == "" && packageNewer(ctx, orcaAddonVersion, managedOrcaVersion(ctx)) {
		return installManagedOrca(ctx)
	}
	if row.Available == "" {
		return errors.New("Den konfigurerte pakkekilden tilbyr ingen nyere versjon")
	}
	args := []string{"--no-remove", "--only-upgrade", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=40", "-y", "install", addon.apt + "=" + row.Available}
	if output, err := addonCommand(ctx, "/usr/bin/apt-get", args...).CombinedOutput(); err != nil {
		log.Printf("APT %s: %v\n%s", addon.id, err, output)
		return errors.New("APT kunne ikke oppdatere tillegget")
	}
	if id == "octoprint" {
		return restartOctoAddon(ctx)
	}
	return nil
}

func installSignedUSBAddon(ctx context.Context, dir string, addon addonPackage, manifest []byte) error {
	current := aptAddonStatus(ctx, addon)
	checker := updates.ServerChecker()
	status, err := checker.CheckSaved(manifest, "usb_"+runtime.GOARCH, current.Installed)
	if err != nil || !status.Available {
		return errors.New("Fant ingen nyere, signert OctoPrint-pakke")
	}
	work, err := os.MkdirTemp(dir, ".addon-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, status.Latest.File)
	pkg, err := os.Create(path)
	if err != nil {
		return err
	}
	err = errors.Join(updates.Download(ctx, status.Latest, pkg), pkg.Close())
	if err != nil {
		return err
	}
	for field, expected := range map[string]string{"Package": addon.apt, "Version": status.Latest.Version, "Architecture": runtime.GOARCH} {
		value, err := addonCommand(ctx, "/usr/bin/dpkg-deb", "--field", path, field).Output()
		if err != nil || strings.TrimSpace(string(value)) != expected {
			return errors.New("Den signerte pakken har feil Debian-metadata")
		}
	}
	if output, err := addonCommand(ctx, "/usr/bin/apt-get", "--no-remove", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=40", "-y", "install", path).CombinedOutput(); err != nil {
		log.Printf("APT OctoPrint: %v\n%s", err, output)
		return errors.New("APT kunne ikke oppdatere OctoPrint-pakken")
	}
	return restartOctoAddon(ctx)
}

func restartOctoAddon(ctx context.Context) error {
	if output, err := addonCommand(ctx, "/usr/bin/systemctl", "restart", "centauri3d-usb.service").CombinedOutput(); err != nil {
		return fmt.Errorf("OctoPrint er oppdatert, men tjenesten kunne ikke starte: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

func (a *app) webAddonUpdates(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !a.controlMutation(w, r) {
			return
		}
	} else if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt")
		return
	}
	a.addonUpdatesAPI(w, r)
}
