package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"centauri3d/bridge"
)

type demoFailurePrinter struct {
	status bridge.Object
	photos int
	pauses int
	refuse bool
}

func (p *demoFailurePrinter) Call(string, string, []byte) (any, error) { return p.status, nil }
func (p *demoFailurePrinter) PhotoContext(context.Context, string) ([]byte, error) {
	p.photos++
	return []byte{0xff, 0xd8, 0xff, 0xd9}, nil
}

func (p *demoFailurePrinter) PauseForFailure(_ string, _ bridge.Object) error {
	p.pauses++
	if p.refuse {
		return errors.New("printer refused")
	}
	return nil
}

func TestFailureDetectionModes(t *testing.T) {
	for _, mode := range []string{"notify", "pause", "pause-refused"} {
		t.Run(mode, func(t *testing.T) {
			m, err := newFailureMonitor(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m.ready = func() bool { return true }
			score := .85
			m.score = func(context.Context, []byte, string) (float64, error) { return score, nil }
			setting := failureSetting{Enabled: true, Mode: "notify", Crop: "right", Interval: 1, PauseThreshold: 90}
			if mode != "notify" {
				setting.Mode = "pause"
			}
			if err = m.configure("demo", setting); err != nil {
				t.Fatal(err)
			}
			p := &demoFailurePrinter{status: bridge.Object{"state": "idle"}, refuse: mode == "pause-refused"}
			slots := make(chan struct{}, 1)
			check := func() { m.check(context.Background(), p, slots, "demo") }
			check()
			if p.photos != 0 {
				t.Fatal("camera used while idle")
			}
			p.status = bridge.Object{"state": "printing", "filename": "cube.gcode", "job_id": "job1", "progress": 32.0}
			check()
			if mode != "notify" && m.samples["demo"].hits != 0 {
				t.Fatal("score below configured threshold counted toward a pause")
			}
			score = .3
			check()
			score = .95
			check()
			if m.event("demo", "") != nil || p.pauses != 0 {
				t.Fatal("detected before two consecutive failures")
			}
			check()
			event := m.event("demo", "")
			if event == nil || event.Score != .95 {
				t.Fatal("missing event after two failed frames")
			}
			check()
			switch mode {
			case "notify":
				if p.pauses != 0 || event.Pause != "" {
					t.Fatal("notify mode attempted pause")
				}
			case "pause":
				if p.pauses != 1 || event.Pause != "requested" {
					t.Fatal("pause mode did not request one pause")
				}
			case "pause-refused":
				if p.pauses != 1 || event.Pause != "failed" {
					t.Fatal("pause failure not reported")
				}
			}
			a := &app{failure: m}
			w := httptest.NewRecorder()
			a.failureImage(w, httptest.NewRequest(http.MethodGet, "/?id=demo&event="+event.ID, nil))
			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" {
				t.Fatalf("event image was unavailable: %v", w.Result())
			}
			p.status = bridge.Object{"state": "printing", "filename": "cube.gcode", "job_id": "job2", "progress": 12.0}
			check()
			check()
			if next := m.event("demo", ""); next == nil || next.ID == event.ID {
				t.Fatal("following print did not get a separate event")
			}
		})
	}
}

func TestFailureIntervalValidation(t *testing.T) {
	m, err := newFailureMonitor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, seconds := range []int{0, 1, 60, 61} {
		err = m.configure("demo", failureSetting{Mode: "notify", Crop: "center", Interval: seconds, PauseThreshold: 80})
		if (err == nil) != (seconds >= 1 && seconds <= 60) {
			t.Fatalf("interval %d: %v", seconds, err)
		}
	}
}

func TestPauseThresholdValidation(t *testing.T) {
	m, err := newFailureMonitor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, percent := range []int{0, 1, 93, 100, 101} {
		setting := failureSetting{Mode: "pause", Crop: "center", Interval: 60, PauseThreshold: percent}
		err = m.configure("demo", setting)
		if (err == nil) != (percent >= 1 && percent <= 100) {
			t.Fatalf("threshold %d: %v", percent, err)
		}
		if err == nil && setting.threshold() != float64(percent)/100 {
			t.Fatalf("threshold %d was not applied", percent)
		}
	}
}
