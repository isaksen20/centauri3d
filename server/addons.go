package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type addonStatus struct {
	Architecture string
	OrcaPath     string
	BwrapVersion string
	BwrapTest    string
	FailureReady bool
}

func (a *app) adminAddons(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	data := addonStatus{Architecture: runtime.GOARCH, OrcaPath: orcaEngine(), FailureReady: a.failure != nil && a.failure.ready()}
	if _, err := os.Stat("/usr/bin/bwrap"); err == nil {
		output, err := exec.CommandContext(ctx, "/usr/bin/bwrap", "--version").Output()
		if err == nil {
			data.BwrapVersion = strings.TrimSpace(string(output))
		} else {
			data.BwrapVersion = "Installert"
		}
		if r.URL.Query().Get("test") == "sandbox" {
			args := append(slicerSandboxBase(), "--", "/usr/bin/true")
			if err := exec.CommandContext(ctx, "/usr/bin/bwrap", args...).Run(); err == nil {
				data.BwrapTest = "Sandkassen startet med Centauri3D-tjenestens rettigheter."
			} else {
				data.BwrapTest = "Sandkassen kunne ikke starte med Centauri3D-tjenestens rettigheter."
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminPage.ExecuteTemplate(w, "addons.html", data); err != nil {
		log.Printf("Kunne ikke vise tillegg: %v", err)
	}
}
