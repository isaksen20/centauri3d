package main

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"runtime"
	"time"

	"centauri3d/internal/updates"
)

var version = "0.3.5-1"

func (a *app) serverUpdate(w http.ResponseWriter, r *http.Request) {
	result, err := a.updates.Check(r.Context(), "server_"+runtime.GOARCH, version, false)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, result)
}

func (a *app) showUpdates(w http.ResponseWriter, r *http.Request) {
	if key, s := a.adminSession(r); key != "" {
		result, err := a.updates.Check(r.Context(), "server_"+runtime.GOARCH, version, true)
		data := adminData{CSRF: s.CSRF, ShowUpdates: true, Update: result}
		if err != nil {
			data.UpdateError = err.Error()
		}
		a.renderAdmin(w, r, data, http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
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
	w.Header().Set("Content-Type", "application/vnd.debian.binary-package")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": result.Latest.File}))
	http.ServeContent(w, r, result.Latest.File, time.Time{}, file)
}
