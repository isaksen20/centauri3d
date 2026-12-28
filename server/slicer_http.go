package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	Printers            []slicerPrinterChoice
}

type slicerPrinterChoice struct {
	ID, Name string
	Selected bool
}

func (a *app) showSlicer(w http.ResponseWriter, data slicerPageData, status int) {
	data.Status = a.slicer.status("")
	data.InstallCommand = strings.TrimSpace(slicerInstallCommand)
	if a.hub != nil {
		a.slicer.mu.Lock()
		selected := a.slicer.config.Printers
		a.slicer.mu.Unlock()
		for _, printer := range a.hub.List() {
			data.Printers = append(data.Printers, slicerPrinterChoice{printer.ID, printer.Name, selected[printer.ID]})
		}
		sort.Slice(data.Printers, func(i, j int) bool { return data.Printers[i].Name < data.Printers[j].Name })
	}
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
	selected := make(map[string]bool)
	for _, id := range r.PostForm["printer"] {
		if a.knownSlicePrinter(id) {
			selected[id] = true
		}
	}
	err := a.slicer.setSelection(r.PostForm.Get("enabled") == "on", selected)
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
	if raw := query.Get("settings"); raw != "" {
		if len(raw) > 512 || json.Unmarshal([]byte(raw), &options.Overrides) != nil {
			fail(w, http.StatusBadRequest, "Ugyldige utskriftsinnstillinger")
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
	if !s.config.allows(printer) || job.ID != id || job.Status != "done" {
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
		if r.Method == http.MethodGet && query.Get("preview") == "1" {
			a.serveSlicePreview(w, r, id, name, entry)
			return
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
			deviceName := sliceUploadName(job, name)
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

var safeSliceName = regexp.MustCompile("[^A-Za-z0-9_.-]+")

func sliceUploadName(job sliceJob, plate string) string {
	model := strings.Trim(safeSliceName.ReplaceAllString(strings.TrimSuffix(job.Name, filepath.Ext(job.Name)), "-"), ".-")
	if len(model) > 32 {
		model = model[:32]
	}
	if model == "" {
		model = "model"
	}
	return model + "-" + job.ID + "-" + plate
}

func (a *app) serveSlicePreview(w http.ResponseWriter, r *http.Request, job, name string, entry *zip.File) {
	data, err := a.slicer.slicePreview(r.Context(), r.URL.Query().Get("id"), job, name, entry)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		fail(w, status, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
}

func (s *slicerState) slicePreview(ctx context.Context, id, job, name string, entry *zip.File) ([]byte, error) {
	s.mu.Lock()
	dir := s.outputs[id]
	current := s.jobs[id].ID == job && s.config.allows(id) && dir != ""
	s.mu.Unlock()
	if !current {
		return nil, os.ErrNotExist
	}
	cache := filepath.Join(dir, name+".png")
	if existing, err := os.ReadFile(cache); err == nil && len(existing) > 0 {
		return existing, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	select {
	case s.previewSlot <- struct{}{}:
		defer func() { <-s.previewSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if existing, err := os.ReadFile(cache); err == nil && len(existing) > 0 {
		return existing, nil
	}
	var image bytes.Buffer
	if err := renderSlicePreview(ctx, entry, &image); err != nil {
		return nil, err
	}
	// Write the cache atomically so a concurrent reader always gets a complete PNG.
	if temp, err := os.CreateTemp(dir, ".preview-*"); err == nil {
		defer os.Remove(temp.Name())
		_, err = temp.Write(image.Bytes())
		if errors.Join(err, temp.Close()) == nil {
			_ = os.Rename(temp.Name(), cache)
		}
	}
	return image.Bytes(), nil
}

func (s *slicerState) uploadedPreview(ctx context.Context, id, name string) ([]byte, error) {
	s.mu.Lock()
	job, dir := s.jobs[id], s.outputs[id]
	s.mu.Unlock()
	if dir == "" || job.Status != "done" {
		return nil, os.ErrNotExist
	}
	for _, plate := range job.Plates {
		if sliceUploadName(job, plate) != name {
			continue
		}
		archive, err := zip.OpenReader(filepath.Join(dir, "result.3mf"))
		if err != nil {
			return nil, err
		}
		defer archive.Close()
		for _, entry := range archive.File {
			if entry.Name == "Metadata/"+plate && entry.UncompressedSize64 <= maxSliceOutput {
				return s.slicePreview(ctx, id, job.ID, plate, entry)
			}
		}
	}
	return nil, os.ErrNotExist
}
