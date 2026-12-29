package main

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"centauri3d/bridge"
)

const (
	failureDefaultInterval  = 60
	failureDefaultThreshold = 80
	failureMaxAge           = 15 * time.Minute
	failureModel            = "/opt/centauri3d-failure/printsheriff.tflite"
	failurePython           = "/opt/centauri3d-failure/bin/python"
	failureScript           = "/usr/lib/centauri3d/score-failure.py"
)

type failureSetting struct {
	Enabled        bool
	Mode           string
	Crop           string
	Interval       int
	PauseThreshold int
	revision       uint64
}

func (s failureSetting) threshold() float64 {
	percent := failureDefaultThreshold
	if s.Mode == "pause" && s.PauseThreshold >= 1 && s.PauseThreshold <= 100 {
		percent = s.PauseThreshold
	}
	return float64(percent) / 100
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
	hits  int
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
}

func newFailureMonitor(dir string) (*failureMonitor, error) {
	m := &failureMonitor{path: filepath.Join(dir, "failure-settings.json"),
		settings: make(map[string]failureSetting), samples: make(map[string]failureSample),
		errors: make(map[string]string), score: scoreFailure, ready: failureRuntimeReady}
	if err := readJSONFile(m.path, &m.settings); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if m.settings == nil {
		m.settings = make(map[string]failureSetting)
	}
	return m, nil
}

func failureRuntimeReady() bool {
	for _, file := range []string{failurePython, failureModel, failureScript} {
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			return false
		}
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

func (m *failureMonitor) configure(id string, setting failureSetting) error {
	if setting.Interval < 1 || setting.Interval > 60 {
		return errors.New("Velg mellom 1 og 60 sekunder")
	}
	if setting.PauseThreshold < 1 || setting.PauseThreshold > 100 {
		return errors.New("Velg en pausetærskel mellom 1 og 100 prosent")
	}
	if (setting.Mode != "notify" && setting.Mode != "pause") ||
		(setting.Crop != "center" && setting.Crop != "left" && setting.Crop != "right") {
		return errors.New("Ugyldige innstillinger for feiloppdagelse")
	}
	if setting.Enabled && !m.ready() {
		return errors.New("Installer PrintSheriff før du aktiverer feiloppdagelse")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, exists := m.settings[id]
	setting.revision = old.revision + 1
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
			sample.hits = 0
			if job["state"] == "idle" || job["state"] == "error" {
				sample.job = nil
			}
			m.samples[id] = sample
		}
		m.mu.Unlock()
		return
	}
	sameJob := bridge.SamePrint(sample.job, job)
	if !sameJob {
		sample.hits = 0
	}
	sample.job = job
	if sample.event != nil && sameJob && bridge.SamePrint(sample.event.job, job) {
		m.mu.Lock()
		if m.settings[id] == setting {
			m.samples[id] = sample
		}
		m.mu.Unlock()
		return
	}

	var frame []byte
	var score float64
	var problem string
	if !m.ready() {
		problem = "PrintSheriff er utilgjengelig på serveren."
	} else {
		select {
		case cameraSlots <- struct{}{}:
			capture, cancel := context.WithTimeout(ctx, 18*time.Second)
			frame, err = printer.PhotoContext(capture, id)
			cancel()
			<-cameraSlots
		default:
			err = errors.New("kameraet er opptatt")
		}
		if err != nil {
			problem = "Kunne ikke hente kamerabildet."
		} else if score, err = m.score(ctx, frame, setting.Crop); err != nil {
			problem = "PrintSheriff kunne ikke analysere bildet."
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.settings[id] != setting || ctx.Err() != nil {
		return
	}
	m.errors[id] = problem
	if problem != "" || score < setting.threshold() {
		sample.hits = 0
	} else {
		sample.hits++
	}
	if sample.hits >= 2 {
		event := &failureEvent{ID: token(12), File: file, Score: score, At: time.Now(), job: job, image: frame}
		if setting.Mode == "pause" {
			event.Pause = "requested"
			if err := printer.PauseForFailure(id, job); err != nil {
				event.Pause = "failed"
			}
		}
		sample.event = event
		sample.hits = 0
	}
	m.samples[id] = sample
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
