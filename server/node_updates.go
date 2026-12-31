package main

import (
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/usbpair"
)

type nodeUpdateRow struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Address string       `json:"address"`
	Admin   string       `json:"-"`
	SSH     template.URL `json:"-"`
}

func (a *app) nodeUpdateRows() []nodeUpdateRow {
	var rows []nodeUpdateRow
	seen := map[string]bool{}
	for _, printer := range a.hub.List() {
		address, err := url.Parse(printer.Address)
		if err != nil || printer.Kind != "marlin" || address.Scheme != "https" || address.Port() != usbpair.Port {
			continue
		}
		fingerprint := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(printer.Fingerprint))
		if fingerprint == "" || seen[fingerprint] {
			continue
		}
		seen[fingerprint] = true
		admin := url.URL{Scheme: "https", Host: net.JoinHostPort(address.Hostname(), defaultAdminPort), Path: "/admin/updates", Fragment: "updates"}
		row := nodeUpdateRow{ID: printer.ID, Name: printer.Name, Address: address.Hostname(), Admin: admin.String()}
		if lanpair.Private(net.ParseIP(row.Address)) {
			row.SSH = template.URL("ssh://" + row.Address)
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *app) manageNodeUpdate(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	id := r.URL.Query().Get("id")
	operation := "status"
	target := ""
	user := ""
	if r.Method == http.MethodPost {
		if !a.controlMutation(w, r) || !adminForm(w, r) {
			return
		}
		id = r.PostForm.Get("id")
		operation = r.PostForm.Get("action")
		target = r.PostForm.Get("version")
		if !validMaintenanceAction(operation) {
			fail(w, http.StatusBadRequest, "Velg en gyldig vedlikeholdshandling.")
			return
		}
		if hostPowerAction(operation) {
			var ok bool
			user, ok = a.maintenancePassword(w, r)
			if !ok {
				return
			}
		} else {
			user = a.administratorName()
		}
	}
	a.dispatchNodeMaintenance(w, r, id, operation, target, user)
}

func validMaintenanceAction(action string) bool {
	return action == "start" || action == "stage" || action == "install" || action == "activate" || hostPowerAction(action)
}

func (a *app) nodeUpdateAPI(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if r.Method == http.MethodGet {
		a.dispatchNodeMaintenance(w, r, id, "status", "", "")
		return
	}
	var action updateActionRequest
	if !readUpdateAction(w, r, &action) {
		return
	}
	if !validMaintenanceAction(action.Action) {
		fail(w, http.StatusBadRequest, "Velg en gyldig vedlikeholdshandling.")
		return
	}
	user := a.administratorName()
	if hostPowerAction(action.Action) {
		var ok bool
		user, ok = a.checkMaintenancePassword(w, r, action.Password)
		if !ok {
			return
		}
	}
	a.dispatchNodeMaintenance(w, r, id, action.Action, action.Version, user)
}

func (a *app) dispatchNodeMaintenance(w http.ResponseWriter, r *http.Request, id, operation, target, user string) {
	if id == "" {
		fail(w, http.StatusBadRequest, "Velg en skrivernode.")
		return
	}
	if operation != "status" {
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		if !a.nodeActionMu.TryLock() {
			fail(w, http.StatusConflict, "Vent til den andre nodeforespørselen er ferdig.")
			return
		}
		defer a.nodeActionMu.Unlock()

		if !hostPowerAction(operation) && a.nodeUpdateTarget != "" && a.nodeUpdateTarget != id {
			for _, linked := range a.hub.List() {
				if linked.ID != a.nodeUpdateTarget || linked.Kind != "marlin" {
					continue
				}
				last, err := a.hub.NodeMaintenance(r.Context(), linked.ID, "status", "")
				if err != nil {
					fail(w, http.StatusConflict, "Sjekk "+linked.Name+" før du starter en ny nodeoppdatering.")
					return
				}
				if last.Auto.Active() || last.Stage.Phase == "checking" || last.Stage.Phase == "downloading" || last.Install.BlocksWork() {
					fail(w, http.StatusConflict, "Fullfør oppdateringen på "+linked.Name+" først.")
					return
				}
				break
			}
		}
	}
	status, err := a.hub.NodeMaintenance(r.Context(), id, operation, target)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if hostPowerAction(operation) {
		log.Printf("Administrator %q ba om strømhandling %s på skrivernode %s", user, operation, id)
		jsonReply(w, http.StatusAccepted, map[string]string{"action": operation})
		return
	}
	if operation != "status" {
		a.nodeUpdateTarget = id
		if err := writeJSONFile(filepath.Join(a.directory, "node-update-target.json"), id); err != nil {
			log.Printf("Kunne ikke lagre aktiv nodeoppdatering: %v", err)
		}
		log.Printf("Administrator %q ba om nodehandling %s på %s", user, operation, id)
	}
	jsonReply(w, http.StatusOK, status)
}

func (a *app) nodeMaintenance(w http.ResponseWriter, r *http.Request, config usbRole, endpoint string) {
	bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	peer, exists := config.Peers[digest(bearer)]
	if !usbpair.ValidToken(bearer) || !exists {
		http.NotFound(w, r)
		return
	}
	if endpoint == "/maintenance/access" {
		a.nodePeerAccess(w, r, digest(bearer), peer)
		return
	}
	if !peer.Maintenance {
		http.NotFound(w, r)
		return
	}
	if endpoint == "/maintenance/printer-power" && r.Method == http.MethodPost {
		a.nodePrinterPower(w, r)
		return
	}
	if endpoint == "/maintenance/octoprint" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
		if action, ok := a.readOctoAction(w, r); ok {
			a.serveOctoManagement(w, r, action, peer.InstallUpdates, peer.Label)
		}
		return
	}
	if endpoint == "/maintenance/octoprint-slicer" {
		a.nodeOctoSlicer(w, r, digest(bearer))
		return
	}
	if endpoint == "/maintenance/addons" {
		a.nodeAddonUpdates(w, r, peer.InstallUpdates)
		return
	}
	switch {
	case (endpoint == "/maintenance/reboot" || endpoint == "/maintenance/shutdown") && r.Method == http.MethodPost:
		action := strings.TrimPrefix(endpoint, "/maintenance/")
		if action == "shutdown" && !peer.Shutdown {
			fail(w, http.StatusForbidden, "Tillat avslutning for hovedserverens paring under Serverrolle på noden.")
			return
		}
		a.performHostPower(w, r, action, peer.Label)
		return
	case (endpoint == "/maintenance/start" || endpoint == "/maintenance/install" || endpoint == "/maintenance/activate") && r.Method == http.MethodPost:
		if !peer.InstallUpdates {
			fail(w, http.StatusForbidden, "Gi hovedserveren installasjonstilgang på noden under Serverrolle.")
			return
		}
		action, target := strings.TrimPrefix(endpoint, "/maintenance/"), r.URL.Query().Get("version")
		var err error
		if action == "start" {
			err = a.queueAutoUpdate(target, peer.Label)
		} else {
			err = a.performUpdate(r.Context(), action, target, peer.Label)
		}
		if err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		jsonReply(w, http.StatusAccepted, bridge.NodeUpdateStatus{Installed: version, Stage: a.stageStatus(), Install: installState(updateAgentState), Auto: a.autoUpdate.status(), CanInstall: true, CanStart: true})
	case endpoint == "/maintenance/update" && r.Method == http.MethodPost:
		if a.autoUpdate.status().Active() {
			fail(w, http.StatusConflict, "Noden har allerede en automatisk installasjon i kø")
			return
		}
		if a.updateStage == nil {
			fail(w, http.StatusServiceUnavailable, "Oppdateringslageret er utilgjengelig")
			return
		}
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		if err := a.updateStage.Start(); err != nil {
			fail(w, http.StatusConflict, "Noden kunne ikke starte en ny klargjøring.")
			return
		}
		log.Printf("Paringen %q ba om oppdateringsklargjøring", peer.Label)
		jsonReply(w, http.StatusAccepted, bridge.NodeUpdateStatus{Installed: version, Stage: a.stageStatus(), Reboot: powerAvailable()})
	case endpoint == "/maintenance/update" && r.Method == http.MethodGet:
		report := bridge.NodeUpdateStatus{Installed: version, Reboot: powerAvailable()}
		report.AllowShutdown = peer.Shutdown
		report.Shutdown = report.Reboot && peer.Shutdown
		var err error
		report.Update, err = a.updateNotice(r.Context())
		report.Stage = a.stageStatus()
		report.Install = installState(updateAgentState)
		report.CanInstall = peer.InstallUpdates && installerAvailable()
		report.CanStart = report.CanInstall
		report.Auto = a.autoUpdate.status()
		if err != nil {
			report.Problem = "Noden kunne ikke sjekke oppdateringer."
		}
		jsonReply(w, http.StatusOK, report)
	default:
		http.NotFound(w, r)
	}
}
