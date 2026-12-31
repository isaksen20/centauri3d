package main

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"runtime"

	"centauri3d/bridge"
	"centauri3d/internal/updates"
)

type controlAlerts struct {
	Update   string                    `json:"update,omitempty"`
	Stage    updates.StageStatus       `json:"stage"`
	Install  installStatus             `json:"install"`
	Auto     updates.AutoInstallStatus `json:"auto"`
	CanStart bool                      `json:"can_start"`
	Problems []string                  `json:"problems,omitempty"`
	Power    bool                      `json:"power"`
	Addons   []bridge.AddonUpdate      `json:"addons,omitempty"`
}

func (a *app) updateNotice(ctx context.Context) (string, error) {
	component := "server_" + runtime.GOARCH
	current, signed, remoteErr := a.updates.CheckSigned(ctx, component, version)

	a.updateNoticeMu.Lock()
	defer a.updateNoticeMu.Unlock()
	path := filepath.Join(a.directory, "update-notice.json")
	var saved []byte
	_ = readJSONFile(path, &saved)
	preferred, _ := a.updates.CheckSaved(saved, component, version)
	if current.Available {
		// An older or temporarily unavailable feed must not clear a newer alert.
		if !preferred.Available {
			preferred = current
		} else if newer, err := a.updates.CheckSaved(signed, component, preferred.Latest.Version); err == nil && newer.Available {
			preferred = current
		}
		if preferred.Latest == current.Latest && !bytes.Equal(saved, signed) {
			if err := writeJSONFile(path, signed); err != nil && remoteErr == nil {
				remoteErr = err
			}
		}
	}
	if preferred.Available {
		return preferred.Latest.Version, remoteErr
	}
	return "", remoteErr
}

func (a *app) showControlAlerts(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	alert := controlAlerts{Power: powerAvailable()}
	var err error
	alert.Update, err = a.updateNotice(r.Context())
	alert.Stage = a.stageStatus()
	alert.Install = installState(updateAgentState)
	alert.Auto = a.autoUpdate.status()
	alert.CanStart = installerAvailable()
	alert.Addons = a.allAddonUpdates(r.Context())
	if alert.Update == "" && alert.Auto.Active() {
		alert.Update = alert.Auto.Version
	}
	if alert.Update == "" && alert.Stage.Phase == "ready" && alert.Stage.Version != "" {
		alert.Update = alert.Stage.Version
	}
	if err != nil {
		alert.Problems = append(alert.Problems, "Serveren kunne ikke sjekke oppdateringer.")
	}
	if alert.Stage.Phase == "failed" {
		alert.Problems = append(alert.Problems, "Serveren kunne ikke klargjøre oppdateringen.")
	}
	if alert.Install.NeedsAttention() {
		alert.Problems = append(alert.Problems, "Serveroppdateringen trenger oppfølging. Se Oppdateringer.")
	}
	if alert.Auto.Phase == "failed" {
		alert.Problems = append(alert.Problems, "Automatisk installasjon stoppet. Se Oppdateringer for status.")
	}
	if a.failure != nil {
		a.failure.mu.Lock()
		for id, setting := range a.failure.settings {
			if setting.Enabled && a.failure.errors[id] != "" {
				alert.Problems = append(alert.Problems, "Feiloppdagelsen trenger tilsyn. Se Innstillinger → Feiloppdagelse.")
				break
			}
		}
		a.failure.mu.Unlock()
	}
	jsonReply(w, http.StatusOK, alert)
}
