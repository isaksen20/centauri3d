package main

import (
	"archive/zip"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"centauri3d/internal/plate"
)

//go:embed admin/install-orca.sh
var slicerInstallCommand string

type slicerPageData struct {
	CSRF, Notice, Error string
	InstallCommand      string
	Status              slicerStatus
}

func (a *app) showSlicer(w http.ResponseWriter, data slicerPageData, status int) {
	data.Status = a.slicer.status("")
	data.InstallCommand = strings.TrimSpace(slicerInstallCommand)
	csp := w.Header().Get("Content-Security-Policy")
	w.Header().Set("Content-Security-Policy", csp+"; script-src 'self'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := adminPage.ExecuteTemplate(w, "slicer.html", data); err != nil {
		log.Printf("Kunne ikke vise slicerinnstillingene: %v", err)
	}
}

func (a *app) adminSlicer(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" || a.slicer == nil {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	data := slicerPageData{CSRF: session.CSRF}
	if r.Method == http.MethodGet {
		a.showSlicer(w, data, http.StatusOK)
		return
	}
	if !adminForm(w, r) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
		return
	}
	err := a.slicer.setEnabled(r.PostForm.Get("enabled") == "on")
	data.Notice = "Slicerinnstillingene er lagret."
	if err != nil {
		data.Error, data.Notice = err.Error(), ""
		a.showSlicer(w, data, http.StatusBadRequest)
		return
	}
	a.showSlicer(w, data, http.StatusOK)
}

func (a *app) knownSlicePrinter(id string) bool {
	if id == "" || a.hub == nil {
		return false
	}
	for _, printer := range a.hub.List() {
		if printer.ID == id {
			return true
		}
	}
	return false
}

func (a *app) slicerAPI(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	printer := query.Get("id")
	if a.slicer == nil || !a.knownSlicePrinter(printer) {
		fail(w, http.StatusNotFound, "Sliceren er utilgjengelig")
		return
	}
	if r.URL.Path == "/v1/slicer/bed" {
		bed, err := a.slicer.bed(printer, query.Get("machine"))
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		jsonReply(w, http.StatusOK, bed)
		return
	}
	if r.Method == http.MethodGet {
		jsonReply(w, http.StatusOK, a.slicer.status(printer))
		return
	}
	if r.URL.Path == "/v1/slicer/profiles" {
		profiles, err := readSlicerProfiles(query.Get("name"), http.MaxBytesReader(w, r.Body, profileLimit+1))
		if err == nil {
			err = a.slicer.importProfiles(printer, profiles)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		jsonReply(w, http.StatusOK, a.slicer.status(printer))
		return
	}
	options := sliceOptions{Machine: query.Get("machine"), Process: query.Get("process"),
		Filament: query.Get("filament"), Embedded: query.Get("embedded") == "1", Arrange: query.Get("arrange") == "1"}
	if raw := query.Get("placement"); raw != "" {
		options.Placement = &plate.Placement{}
		if len(raw) > 256 || json.Unmarshal([]byte(raw), options.Placement) != nil || raw == "null" {
			fail(w, http.StatusBadRequest, "Ugyldig plassering på byggeplaten")
			return
		}
	}
	if err := a.slicer.start(printer, query.Get("name"), options, http.MaxBytesReader(w, r.Body, maxSliceModel+1)); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	jsonReply(w, http.StatusAccepted, a.slicer.status(printer))
}

func (a *app) slicerResult(w http.ResponseWriter, r *http.Request) {
	if a.slicer == nil || !a.knownSlicePrinter(r.URL.Query().Get("id")) {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	id, name := query.Get("job"), query.Get("file")
	s := a.slicer
	s.mu.Lock()
	printer := query.Get("id")
	job := s.jobs[printer]
	if !s.config.Enabled || job.ID != id || job.Status != "done" {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(s.outputs[printer], "result.3mf"))
	s.mu.Unlock()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	if name == "result.3mf" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="result.3mf"`)
		http.ServeContent(w, r, name, info.ModTime(), file)
		return
	}
	if !slicePlate.MatchString("Metadata/" + name) {
		http.NotFound(w, r)
		return
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	for _, entry := range archive.File {
		if entry.Name != "Metadata/"+name || entry.UncompressedSize64 > maxSliceOutput {
			continue
		}
		part, err := entry.Open()
		if err != nil {
			break
		}
		defer part.Close()
		if r.Method == http.MethodPost {
			select {
			case a.uploads <- struct{}{}:
				defer func() { <-a.uploads }()
			default:
				fail(w, 429, "Vent til en opplasting er ferdig")
				return
			}
			deviceName := "slicer-" + id + "-" + name
			value, err := a.hub.UploadWhenIdle(printer, deviceName, part)
			if err != nil {
				fail(w, http.StatusUnprocessableEntity, err.Error())
				return
			}
			jsonReply(w, http.StatusOK, value)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		w.Header().Set("Content-Length", fmt.Sprint(entry.UncompressedSize64))
		_, _ = io.Copy(w, part)
		return
	}
	http.NotFound(w, r)
}
