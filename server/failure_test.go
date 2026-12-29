package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"centauri3d/bridge"
)

type demoFailurePrinter struct {
	status bridge.Object
	photos int
	pauses int
	refuse bool
	frozen bool
}

func (p *demoFailurePrinter) Call(string, string, []byte) (any, error) { return p.status, nil }
func (p *demoFailurePrinter) PhotoContext(context.Context, string) ([]byte, error) {
	p.photos++
	if p.frozen {
		return []byte{0xff, 0xd8, 0xff, 0xd9}, nil
	}
	time.Sleep(5 * time.Millisecond)
	return []byte{0xff, 0xd8, byte(p.photos), 0xff, 0xd9}, nil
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
			m.window = 150 * time.Millisecond
			score := .85
			setting := failureSetting{Enabled: true, Mode: "notify", Crop: "right", Interval: 1, PauseThreshold: 90, ImmediateThreshold: 99}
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
			first := true
			m.score = func(context.Context, []byte, string) (float64, error) {
				if first {
					first = false
					return score, nil
				}
				return .3, nil
			}
			check()
			if m.event("demo", "") != nil || p.pauses != 0 {
				t.Fatal("unconfirmed first frame triggered an event")
			}
			m.score = func(context.Context, []byte, string) (float64, error) { return .95, nil }
			p.frozen = true
			check()
			if m.event("demo", "") != nil {
				t.Fatal("duplicate frames confirmed a failure")
			}
			p.frozen = false
			check()
			event := m.event("demo", "")
			if event == nil || event.Score != .95 {
				t.Fatal("missing event after confirmation window")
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
		err = m.configure("demo", failureSetting{Mode: "notify", Crop: "center", Interval: seconds, PauseThreshold: 80, ImmediateThreshold: 97})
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
		setting := failureSetting{Mode: "pause", Crop: "center", Interval: 60, PauseThreshold: percent, ImmediateThreshold: 100}
		err = m.configure("demo", setting)
		if (err == nil) != (percent >= 1 && percent <= 100) {
			t.Fatalf("threshold %d: %v", percent, err)
		}
		if err == nil && setting.threshold() != float64(percent)/100 {
			t.Fatalf("threshold %d was not applied", percent)
		}
	}
}

func TestImmediatePauseThreshold(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		immediate int
		score     float64
		pause     bool
	}{
		{"notify", 97, .99, false},
		{"pause", 97, .97, true},
		{"pause", 98, .97, false},
	} {
		m, err := newFailureMonitor(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		m.window = 0 // Prevent additional frames, independently of configured score.
		m.ready = func() bool { return true }
		m.score = func(context.Context, []byte, string) (float64, error) { return tc.score, nil }
		setting := failureSetting{Enabled: true, Mode: tc.mode, Crop: "center",
			Interval: 1, PauseThreshold: 80, ImmediateThreshold: tc.immediate}
		if err := m.configure("demo", setting); err != nil {
			t.Fatal(err)
		}
		printer := &demoFailurePrinter{status: bridge.Object{"state": "printing", "filename": "cube.gcode", "job_id": "job1"}}
		m.check(context.Background(), printer, make(chan struct{}, 1), "demo")
		if (printer.pauses == 1) != tc.pause || printer.photos != 1 {
			t.Fatalf("%s with %.2f and threshold %d: %d pauses, %d photos", tc.mode, tc.score, tc.immediate, printer.pauses, printer.photos)
		}
	}
	if got := (failureSetting{}).ImmediatePercent(); got != 97 {
		t.Fatalf("default immediate threshold = %d", got)
	}
	if got := (failureSetting{PauseThreshold: 99}).ImmediatePercent(); got != 99 {
		t.Fatalf("legacy pause threshold was lowered: %d", got)
	}
}
