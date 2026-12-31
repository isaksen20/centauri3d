package main

import (
	"crypto/subtle"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"time"

	"centauri3d/bridge"
)

func controlView(value string) string {
	if value == "touch" {
		return value
	}
	return "web"
}

func controlLocation(view string) string {
	if view == "touch" {
		return "/admin/control?view=touch"
	}
	return "/admin/control"
}

func (a *app) controlRoutes(routes *http.ServeMux) {
	routes.HandleFunc("GET /admin/control", a.showControl)
	routes.HandleFunc("POST /admin/control/printer-test", a.testNewPrinter)
	routes.HandleFunc("GET /admin/control/alerts", a.showControlAlerts)
	routes.HandleFunc("POST /admin/control/power", a.hostPower)
	routes.HandleFunc("POST /admin/control/setup", a.finishControlSetup)
	for _, asset := range []struct{ name, contentType string }{
		{"control.css", "text/css; charset=utf-8"},
		{"control.js", "text/javascript; charset=utf-8"},
		{"control-toolbar.js", "text/javascript; charset=utf-8"},
		{"octoprint-control.js", "text/javascript; charset=utf-8"},
		{"printer-wizard.js", "text/javascript; charset=utf-8"},
	} {
		routes.HandleFunc("GET /admin/"+asset.name, func(w http.ResponseWriter, r *http.Request) {
			data, _ := adminFiles.ReadFile("admin/" + asset.name)
			w.Header().Set("Content-Type", asset.contentType)
			w.Write(data)
		})
	}
	routes.HandleFunc("GET /admin/control/octoprint", a.webOctoManagement)
	routes.HandleFunc("POST /admin/control/octoprint", a.webOctoManagement)
	routes.HandleFunc("GET /admin/control/data/{op}", a.controlData)
	routes.HandleFunc("POST /admin/control/action", a.controlAction)
	routes.HandleFunc("POST /admin/control/connect-serial", func(w http.ResponseWriter, r *http.Request) {
		if a.controlMutation(w, r) {
			a.serialEndpoint(w, r, false)
		}
	})
	routes.HandleFunc("POST /admin/control/disconnect-serial", func(w http.ResponseWriter, r *http.Request) {
		if a.controlMutation(w, r) {
			a.disconnectSerial(w, r, false)
		}
	})
	routes.HandleFunc("POST /admin/control/upload", a.controlUpload)
}

func (a *app) showControl(w http.ResponseWriter, r *http.Request) {
	view := controlView(r.URL.Query().Get("view"))
	key, session := a.adminSession(r)
	if a.setupPending() || key == "" {
		pending := a.setupPending()
		a.renderAdmin(w, r, adminData{Setup: pending, Login: !pending, ControlLogin: true, ControlView: view}, http.StatusOK)
		return
	}
	a.credentialMu.RLock()
	wizard := a.credentials.ControlSetup
	a.credentialMu.RUnlock()
	adding := r.URL.Query().Get("add") == "1" && !wizard
	a.renderControl(w, adminData{CSRF: session.CSRF, ControlView: view, AddingPrinter: adding}, http.StatusOK, wizard || adding)
}

func (a *app) testNewPrinter(w http.ResponseWriter, r *http.Request) {
	if !a.controlMutation(w, r) || !adminForm(w, r) {
		return
	}
	select {
	case a.discovery <- struct{}{}:
		defer func() { <-a.discovery }()
	default:
		fail(w, http.StatusTooManyRequests, "Et søk eller en tilkoblingstest pågår allerede")
		return
	}
	value := r.PostForm.Get
	d := bridge.Device{Kind: value("kind"), Address: value("address"), Name: value("name"),
		Key: value("api_key"), Camera: value("camera"), Fingerprint: value("fingerprint")}
	report, err := a.hub.Probe(d)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, report)
}

func (a *app) renderControl(w http.ResponseWriter, data adminData, status int, wizard bool) {
	data.USBAvailable = a.usbAvailable
	data.Printers = a.hub.List()
	sort.Slice(data.Printers, func(i, j int) bool { return data.Printers[i].Name < data.Printers[j].Name })
	page := "control.html"
	if wizard {
		page = "control-setup.html"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := adminPage.ExecuteTemplate(w, page, data); err != nil {
		log.Printf("Kunne ikke vise Centauri3D Control: %v", err)
	}
}

func (a *app) finishControlSetup(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin/control", http.StatusSeeOther)
		return
	}
	if !adminForm(w, r) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
		return
	}
	view := controlView(r.PostForm.Get("view"))
	a.credentialMu.Lock()
	defer a.credentialMu.Unlock()
	next := a.credentials
	if next.ControlSetup {
		next.ControlSetup = false
		if err := writeJSONFile(filepath.Join(a.directory, "credentials.json"), next); err != nil {
			a.renderControl(w, adminData{CSRF: session.CSRF, ControlView: view, Error: "Kunne ikke lagre oppsettet."}, http.StatusInternalServerError, true)
			return
		}
		a.credentials = next
	}
	http.Redirect(w, r, controlLocation(view), http.StatusSeeOther)
}

func (a *app) controlData(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	switch op := r.PathValue("op"); op {
	case "status", "files", "timelapses":
		result, err := a.hub.Call(op, r.URL.Query().Get("id"), nil)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if op == "status" {
			a.addStatusDetails(r.URL.Query().Get("id"), result)
			a.updateSerialStatus(r.URL.Query().Get("id"), result)
		}
		jsonReply(w, http.StatusOK, result)
	case "failure-image":
		a.failureImage(w, r)
	case "preview":
		a.filePreview(w, r)
	case "camera":
		a.streamCamera(w, r, func() bool {
			key, _ := a.adminSession(r)
			return key != ""
		})
	case "timelapse":
		a.timelapse(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (a *app) controlMutation(w http.ResponseWriter, r *http.Request) bool {
	key, session := a.adminSession(r)
	if key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return false
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.Header.Get("X-Centauri3D-CSRF"))) != 1 {
		fail(w, http.StatusForbidden, "Ugyldig skjemaøkt.")
		return false
	}
	return true
}

func (a *app) controlAction(w http.ResponseWriter, r *http.Request) {
	if !a.controlMutation(w, r) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		fail(w, http.StatusBadRequest, "Ugyldig forespørsel.")
		return
	}
	if !allowSafetyAction(body) {
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
	}
	result, err := a.hub.Call("action", r.URL.Query().Get("id"), body)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, result)
}

func (a *app) controlUpload(w http.ResponseWriter, r *http.Request) {
	if !a.controlMutation(w, r) {
		return
	}
	if !a.maintenanceRequest(w) {
		return
	}
	defer a.maintenance.leave()
	select {
	case a.uploads <- struct{}{}:
		defer func() { <-a.uploads }()
	default:
		fail(w, http.StatusTooManyRequests, "Vent til den pågående overføringen er ferdig.")
		return
	}
	query := r.URL.Query()
	controller := http.NewResponseController(w)
	controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
	controller.SetWriteDeadline(time.Now().Add(12 * time.Minute))
	result, err := a.hub.UploadFromControl(r.Context(), query.Get("id"), query.Get("file"), http.MaxBytesReader(w, r.Body, bridge.MaxUpload))
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, result)
}
