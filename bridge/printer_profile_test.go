package bridge

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrinterProfileRoundTripAndIdleGuard(t *testing.T) {
	state := "standby"
	fakeLAN(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/server/info":
			return 200, `{"result":{"klippy_state":"ready"}}`
		case "/printer/objects/list":
			return 200, `{"result":{"objects":["print_stats"]}}`
		case "/printer/objects/query":
			return 200, `{"result":{"status":{"print_stats":{"state":"` + state + `"}}}}`
		default:
			t.Errorf("unexpected printer request: %s", r.URL)
			return 404, ""
		}
	})
	path := filepath.Join(t.TempDir(), "printers.json")
	if err := os.WriteFile(path, []byte(`[{"id":"one","name":"Example","kind":"moonraker","address":"192.168.1.2:7125","key":"private"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	hub, err := NewHub(path)
	if err != nil {
		t.Fatal(err)
	}
	if hub.List()[0].Profile != nil {
		t.Fatal("legacy printer should have no profile")
	}
	args := []byte(`{"profile":{"x":220,"y":220,"z":250,"shape":"circle","origin":"center","origin_x":-115.5,"origin_y":2.25,"extruders":1,"nozzle":0.4,"limits":{"x_min":-110,"x_max":110,"z_min":0,"z_max":250,"nozzle_max":285}}}`)
	result, err := hub.Call("printer_profile", "one", args)
	if err != nil || result.(Device).Key != "" || result.(Device).Profile.X != 220 {
		t.Fatalf("saving profile: %v, %v", result, err)
	}
	state = "paused"
	if _, err := hub.Call("printer_profile", "one", args); err != nil {
		t.Fatalf("unchanged profile should not require an idle printer: %v", err)
	}
	changed := strings.Replace(string(args), `"nozzle_max":285`, `"nozzle_max":290`, 1)
	if _, err := hub.Call("printer_profile", "one", []byte(changed)); err == nil {
		t.Fatal("paused job allowed a temperature reference change")
	}
	if _, err := hub.Call("printer_profile", "one", []byte(`{"profile":null}`)); err == nil {
		t.Fatal("paused job allowed a profile change")
	}
	result, err = hub.Rename("one", "Example renamed")
	if err != nil || result.(Device).Profile == nil {
		t.Fatalf("rename should preserve profile: %v, %v", result, err)
	}
	again, err := NewHub(path)
	if err != nil || again.List()[0].Profile.Z != 250 {
		t.Fatalf("reload profile: %v", err)
	}
	if got := again.List()[0].Profile; got.OriginX != -115.5 || got.OriginY != 2.25 {
		t.Fatalf("offsets did not survive rename and reload: %+v", got)
	}
	returned := again.List()[0]
	if value, present := returned.Profile.Limits["z_min"]; !present || value != 0 || returned.Profile.Limits["nozzle_max"] != 285 {
		t.Fatalf("limits did not survive rename and reload: %+v", returned.Profile.Limits)
	}
	returned.Profile.X = 91
	returned.Profile.Limits["nozzle_max"] = 100
	if current := again.List()[0].Profile; current.X != 220 || current.Limits["nozzle_max"] != 285 {
		t.Fatal("client must not be able to modify stored profile")
	}
	state = "standby"
	legacy := []byte(`{"profile":{"model":"Updated by an older client","x":220,"y":220,"z":250,"shape":"circle","origin":"center","extruders":1,"nozzle":0.4}}`)
	if result, err := again.Call("printer_profile", "one", legacy); err != nil || result.(Device).Profile.Limits["nozzle_max"] != 285 {
		t.Fatalf("legacy edit lost reference limits: %v, %v", result, err)
	}
	cleared := strings.Replace(string(legacy), `"nozzle":0.4`, `"nozzle":0.4,"limits":{}`, 1)
	if result, err := again.Call("printer_profile", "one", []byte(cleared)); err != nil || len(result.(Device).Profile.Limits) != 0 {
		t.Fatalf("explicit empty limits did not clear saved references: %v, %v", result, err)
	}
	if _, err := again.Call("printer_profile", "one", []byte(`{"profile":null}`)); err != nil || again.List()[0].Profile != nil {
		t.Fatalf("remove profile: %v", err)
	}
}

func TestValidatePrinterProfileLimits(t *testing.T) {
	p := PrinterProfile{X: 220, Y: 220, Z: 240, Shape: "rectangle", Origin: "corner", Nozzle: 0.4, Extruders: 1}
	for _, invalid := range []map[string]float64{
		{"x_min": 0}, {"y_max": 250}, {"z_min": 1, "z_max": 0}, {"z_min": 0, "z_max": 0},
		{"x_min": -10001, "x_max": 100}, {"y_min": math.NaN(), "y_max": 100},
		{"nozzle_max": 0}, {"bed_max": math.Inf(1)}, {"chamber_max": 1001}, {"unknown": 1},
	} {
		p.Limits = invalid
		if validateProfile(p) == nil {
			t.Errorf("invalid limits accepted: %v", invalid)
		}
	}
	p.Limits = map[string]float64{"x_min": -30, "x_max": 0, "chamber_max": 85.5}
	if err := validateProfile(p); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePrinterProfile(t *testing.T) {
	p := PrinterProfile{X: 220, Y: 200, Z: 240, Shape: "circle", Origin: "center", Nozzle: 0.4, Extruders: 1}
	if validateProfile(p) == nil {
		t.Fatal("round build plate accepted different X and Y")
	}
	p.Y = p.X
	if err := validateProfile(p); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []float64{3000.01, -3000.01, math.Inf(1), math.NaN()} {
		p.OriginY = invalid
		if validateProfile(p) == nil {
			t.Fatalf("invalid offset %v was accepted", invalid)
		}
	}
	p.OriginY = 0
	p.Nozzle = 4
	if validateProfile(p) == nil {
		t.Fatal("invalid nozzle diameter was accepted")
	}
}
