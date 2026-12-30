package main

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"centauri3d/bridge"
	"centauri3d/internal/usbpair"
)

type nodeUpdateRow struct {
	ID, Name, Address, Admin string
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
		rows = append(rows, nodeUpdateRow{printer.ID, printer.Name, address.Hostname(), admin.String()})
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
		if operation != "stage" && operation != "reboot" && operation != "install" && operation != "activate" {
			fail(w, http.StatusBadRequest, "Velg en gyldig vedlikeholdshandling.")
			return
		}
		if operation != "stage" {
			var ok bool
			user, ok = a.maintenancePassword(w, r)
			if !ok {
				return
			}
		} else {
			a.credentialMu.RLock()
			user = a.credentials.User
			a.credentialMu.RUnlock()
		}
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		if !a.nodeActionMu.TryLock() {
			fail(w, http.StatusConflict, "Vent til den andre nodeforespørselen er ferdig.")
			return
		}
		defer a.nodeActionMu.Unlock()

		if operation != "reboot" && a.nodeUpdateTarget != "" && a.nodeUpdateTarget != id {
			for _, linked := range a.hub.List() {
				if linked.ID != a.nodeUpdateTarget || linked.Kind != "marlin" {
					continue
				}
				last, err := a.hub.NodeMaintenance(r.Context(), linked.ID, "status", "")
				if err != nil {
					fail(w, http.StatusConflict, "Sjekk "+linked.Name+" før du starter en ny nodeoppdatering.")
					return
				}
				if last.Stage.Phase == "checking" || last.Stage.Phase == "downloading" || last.Install.BlocksWork() {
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
	if operation == "reboot" {
		log.Printf("Administrator %q ba om omstart av skriver-node %s", user, id)
		jsonReply(w, http.StatusAccepted, map[string]string{"action": "reboot"})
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
	if !usbpair.ValidToken(bearer) || !exists || !peer.Maintenance {
		http.NotFound(w, r)
		return
	}
	switch {
	case endpoint == "/maintenance/reboot" && r.Method == http.MethodPost:
		a.performHostPower(w, r, "reboot", peer.Label)
		return
	case (endpoint == "/maintenance/install" || endpoint == "/maintenance/activate") && r.Method == http.MethodPost:
		if !peer.InstallUpdates {
			fail(w, http.StatusForbidden, "Gi hovedserveren installasjonstilgang på noden under Serverrolle.")
			return
		}
		if err := a.performUpdate(r.Context(), strings.TrimPrefix(endpoint, "/maintenance/"), r.URL.Query().Get("version"), peer.Label); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		jsonReply(w, http.StatusAccepted, bridge.NodeUpdateStatus{Installed: version, Stage: a.stageStatus(), Install: installState(updateAgentState), CanInstall: true})
	case endpoint == "/maintenance/update" && r.Method == http.MethodPost:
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
		var err error
		report.Update, err = a.updateNotice(r.Context())
		report.Stage = a.stageStatus()
		report.Install = installState(updateAgentState)
		report.CanInstall = peer.InstallUpdates && installerAvailable()
		if err != nil {
			report.Problem = "Noden kunne ikke sjekke oppdateringer."
		}
		jsonReply(w, http.StatusOK, report)
	default:
		http.NotFound(w, r)
	}
}
