package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"centauri3d/bridge"
)

const (
	failureDefaultInterval  = 60
	failureDefaultThreshold = 80
	failureDefaultImmediate = 97
	failureMaxAge           = 15 * time.Minute
	failureConfirmWindow    = 15 * time.Second
	failureModel            = "/opt/centauri3d-failure/printsheriff.tflite"
	failurePython           = "/opt/centauri3d-failure/bin/python"
	failureScript           = "/usr/lib/centauri3d/score-failure.py"
)

type failureSetting struct {
	Enabled            bool
	Mode               string
	Crop               string
	Interval           int
	PauseThreshold     int
	ImmediateThreshold int
	revision           uint64
}

func (s failureSetting) threshold() float64 {
	percent := failureDefaultThreshold
	if s.Mode == "pause" && s.PauseThreshold >= 1 && s.PauseThreshold <= 100 {
		percent = s.PauseThreshold
	}
	return float64(percent) / 100
}

func (s failureSetting) ImmediatePercent() int {
	if s.ImmediateThreshold >= 1 && s.ImmediateThreshold <= 100 {
		return s.ImmediateThreshold
	}
	return max(failureDefaultImmediate, s.PauseThreshold)
}

func (s failureSetting) immediate(score float64) bool {
	return s.Mode == "pause" && score >= float64(s.ImmediatePercent())/100
}

type failureEvent struct {
	ID    string    `json:"id"`
	File  string    `json:"file"`
	Score float64   `json:"score"`
	At    time.Time `json:"at"`
	Pause string    `json:"pause"`
	job   bridge.Object
	image []byte
}

type failureSample struct {
	job   bridge.Object
	event *failureEvent
}

type failureMonitor struct {
	mu       sync.Mutex
	path     string
	settings map[string]failureSetting
	samples  map[string]failureSample
	errors   map[string]string
	score    func(context.Context, []byte, string) (float64, error)
	ready    func() bool
	window   time.Duration
}

func newFailureMonitor(dir string) (*failureMonitor, error) {
	m := &failureMonitor{path: filepath.Join(dir, "failure-settings.json"),
		settings: make(map[string]failureSetting), samples: make(map[string]failureSample),
		errors: make(map[string]string), score: scoreFailure, ready: failureRuntimeReady, window: failureConfirmWindow}
	if err := readJSONFile(m.path, &m.settings); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if m.settings == nil {
		m.settings = make(map[string]failureSetting)
	}
	return m, nil
}

func failureRuntimeReady() bool {
	if _, err := exec.LookPath(failurePython); err != nil {
		return false
	}
	for _, path := range []string{failureModel, failureScript} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
		file, err := os.Open(path)
		if err != nil {
			return false
		}
		file.Close()
	}
	return true
}

func scoreFailure(ctx context.Context, jpeg []byte, crop string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/nice", "-n", "10", failurePython, "-I", failureScript, failureModel, crop)
	cmd.Stdin = bytes.NewReader(jpeg)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	score, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
		return 0, errors.New("Ugyldig score fra detektoren")
	}
	return score, nil
}

func (a *app) hasFailurePrinter(id string) bool {
	return a.failure != nil && id != "" &&
		slices.ContainsFunc(a.hub.List(), func(d bridge.Device) bool { return d.ID == id })
}

func (m *failureMonitor) configuration(id string) failureSetting {
	m.mu.Lock()
	defer m.mu.Unlock()
	setting := m.settings[id]
	if setting.Mode == "" {
		setting.Mode = "notify"
	}
	if setting.Crop == "" {
		setting.Crop = "center"
	}
	if setting.Interval == 0 {
		setting.Interval = failureDefaultInterval
	}
	if setting.PauseThreshold == 0 {
		setting.PauseThreshold = failureDefaultThreshold
	}
	setting.ImmediateThreshold = setting.ImmediatePercent()
	return setting
}

func (a *app) failureSettingsAPI(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !a.hasFailurePrinter(id) {
		fail(w, http.StatusNotFound, "Skriveren er ikke lagt til")
		return
	}
	if r.Method == http.MethodPut {
		var setting failureSetting
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&setting) != nil || decoder.Decode(new(any)) != io.EOF {
			fail(w, http.StatusBadRequest, "Ugyldige innstillinger for feiloppdagelse")
			return
		}
		if err := a.failure.configure(id, setting); err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	jsonReply(w, http.StatusOK, struct {
		Ready    bool           `json:"ready"`
		Settings failureSetting `json:"settings"`
	}{a.failure.ready(), a.failure.configuration(id)})
}

func (m *failureMonitor) configure(id string, setting failureSetting) error {
	if setting.Interval < 1 || setting.Interval > 60 {
		return errors.New("Velg mellom 1 og 60 sekunder")
	}
	if setting.PauseThreshold < 1 || setting.PauseThreshold > 100 {
		return errors.New("Velg en pausetærskel mellom 1 og 100 prosent")
	}
	if setting.ImmediateThreshold < setting.PauseThreshold || setting.ImmediateThreshold > 100 {
		return errors.New("Terskelen for umiddelbar pause må være minst like høy som den vanlige pausetærskelen")
	}
	if (setting.Mode != "notify" && setting.Mode != "pause") ||
		(setting.Crop != "center" && setting.Crop != "left" && setting.Crop != "right") {
		return errors.New("Ugyldige innstillinger for feiloppdagelse")
	}
	if setting.Enabled && !m.ready() {
		return errors.New("PrintSheriff er ikke tilgjengelig. Kjør sudo /usr/lib/centauri3d/install-failure-detection på serveren, og åpne innstillingene på nytt.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, exists := m.settings[id]
	setting.revision = old.revision
	if exists && old == setting {
		return nil
	}
	setting.revision++
	m.settings[id] = setting
	if err := writeJSONFile(m.path, m.settings); err != nil {
		if exists {
			m.settings[id] = old
		} else {
			delete(m.settings, id)
		}
		return err
	}
	delete(m.samples, id)
	delete(m.errors, id)
	return nil
}

func (m *failureMonitor) run(ctx context.Context, a *app) {
	type schedule struct {
		setting failureSetting
		next    time.Time
	}
	queue := make(map[string]schedule)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		now := time.Now()
		printers := a.hub.List()
		m.mu.Lock()
		active := make(map[string]failureSetting)
		for _, printer := range printers {
			if setting := m.settings[printer.ID]; setting.Enabled {
				active[printer.ID] = setting
			}
		}
		m.mu.Unlock()
		for id := range queue {
			if _, ok := active[id]; !ok {
				delete(queue, id)
			}
		}
		for _, printer := range printers {
			id := printer.ID
			setting, enabled := active[id]
			planned := queue[id]
			if !enabled || (planned.setting == setting && now.Before(planned.next)) {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			interval := setting.Interval
			if interval < 1 || interval > 60 {
				interval = failureDefaultInterval
			}
			queue[id] = schedule{setting, time.Now().Add(time.Duration(interval) * time.Second)}
			m.check(ctx, a.hub, a.cameraSlots, id)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type failurePrinter interface {
	Call(op, id string, data []byte) (any, error)
	PhotoContext(context.Context, string) ([]byte, error)
	PauseForFailure(string, bridge.Object) error
}

func (m *failureMonitor) check(ctx context.Context, printer failurePrinter, cameraSlots chan struct{}, id string) {
	m.mu.Lock()
	setting, sample := m.settings[id], m.samples[id]
	m.mu.Unlock()
	if !setting.Enabled {
		return
	}
	raw, err := printer.Call("status", id, nil)
	job, _ := raw.(bridge.Object)
	file, _ := job["filename"].(string)
	if err != nil || job["state"] != "printing" || file == "" ||
		(job["job_outcome"] != "" && job["job_outcome"] != nil) {
		m.mu.Lock()
		if m.settings[id] == setting {
			if job["state"] == "idle" || job["state"] == "error" {
				sample.job = nil
			}
			m.samples[id] = sample
		}
		m.mu.Unlock()
		return
	}
	sameJob := bridge.SamePrint(sample.job, job)
	sample.job = job
	if sample.event != nil && sameJob && bridge.SamePrint(sample.event.job, job) {
		m.mu.Lock()
		if m.settings[id] == setting {
			m.samples[id] = sample
		}
		m.mu.Unlock()
		return
	}

	frame, score, problem := m.measure(ctx, printer, cameraSlots, id, setting.Crop)
	var confirmed bool
	if problem == "" && score >= setting.threshold() {
		confirmed = setting.immediate(score)
		if !confirmed {
			frame, score, confirmed = m.confirm(ctx, printer, cameraSlots, id, setting, frame)
		}
		if confirmed {
			raw, err := printer.Call("status", id, nil)
			current, _ := raw.(bridge.Object)
			confirmed = err == nil && current["state"] == "printing" && bridge.SamePrint(job, current)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.settings[id] != setting || ctx.Err() != nil {
		return
	}
	m.errors[id] = problem
	if confirmed {
		event := &failureEvent{ID: token(12), File: file, Score: score, At: time.Now(), job: job, image: frame}
		if setting.Mode == "pause" {
			event.Pause = "requested"
			if err := printer.PauseForFailure(id, job); err != nil {
				event.Pause = "failed"
			}
		}
		sample.event = event
	}
	m.samples[id] = sample
}

func captureFailureFrame(ctx context.Context, printer failurePrinter, cameraSlots chan struct{}, id string) ([]byte, error) {
	select {
	case cameraSlots <- struct{}{}:
		defer func() { <-cameraSlots }()
	default:
		return nil, errors.New("kameraet er opptatt")
	}
	capture, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	return printer.PhotoContext(capture, id)
}

func (m *failureMonitor) measure(ctx context.Context, printer failurePrinter, cameraSlots chan struct{}, id, crop string) ([]byte, float64, string) {
	if !m.ready() {
		return nil, 0, "PrintSheriff er utilgjengelig på serveren."
	}
	frame, err := captureFailureFrame(ctx, printer, cameraSlots, id)
	if err != nil {
		return nil, 0, "Kunne ikke hente kamerabildet."
	}
	score, err := m.score(ctx, frame, crop)
	if err != nil {
		return nil, 0, "PrintSheriff kunne ikke analysere bildet."
	}
	return frame, score, ""
}

func (m *failureMonitor) confirm(ctx context.Context, printer failurePrinter, cameraSlots chan struct{}, id string, setting failureSetting, first []byte) ([]byte, float64, bool) {
	window, cancel := context.WithTimeout(ctx, m.window)
	defer cancel()
	seen := map[[sha256.Size]byte]bool{sha256.Sum256(first): true}
	var best []byte
	var bestScore float64
	var count, hits int
	for window.Err() == nil {
		m.mu.Lock()
		unchanged := m.settings[id] == setting
		m.mu.Unlock()
		if !unchanged {
			return nil, 0, false
		}
		frame, err := captureFailureFrame(window, printer, cameraSlots, id)
		if err == nil && window.Err() == nil {
			key := sha256.Sum256(frame)
			if !seen[key] {
				seen[key] = true
				score, err := m.score(window, frame, setting.Crop)
				if err == nil && window.Err() == nil {
					if setting.immediate(score) {
						return frame, score, true
					}
					count++
					if score >= setting.threshold() {
						hits++
						if best == nil || score > bestScore {
							best, bestScore = frame, score
						}
					}
				}
				continue
			}
		}
		// Give a snapshot-only camera time to deliver a fresh frame.
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-window.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return best, bestScore, ctx.Err() == nil && hits >= 2 && hits*3 >= count*2
}

func (m *failureMonitor) event(id, eventID string) *failureEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	event := m.samples[id].event
	if event == nil || time.Since(event.At) > failureMaxAge || (eventID != "" && event.ID != eventID) {
		return nil
	}
	return event
}

func (a *app) addFailureStatus(id string, payload any) {
	status, ok := payload.(bridge.Object)
	if a.failure == nil || !ok {
		return
	}
	if event := a.failure.event(id, ""); event != nil {
		if (status["state"] == "printing" || status["state"] == "paused") && !bridge.SamePrint(event.job, status) {
			return
		}
		status["failure_detection"] = event
		if event.Pause == "requested" && status["state"] == "paused" && bridge.SamePrint(event.job, status) && status["pause_reason"] != "filament_runout" {
			status["pause_reason"] = "print_failure"
		}
	}
}

func (a *app) failureImage(w http.ResponseWriter, r *http.Request) {
	if a.failure == nil || r.URL.Query().Get("event") == "" {
		http.NotFound(w, r)
		return
	}
	event := a.failure.event(r.URL.Query().Get("id"), r.URL.Query().Get("event"))
	if event == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(event.image)
}
