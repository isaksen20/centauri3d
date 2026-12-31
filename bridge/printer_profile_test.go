package bridge

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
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
	args := []byte(`{"profile":{"x":220,"y":220,"z":250,"shape":"circle","origin":"center","origin_x":-115.5,"origin_y":2.25,"extruders":1,"nozzle":0.4}}`)
	result, err := hub.Call("printer_profile", "one", args)
	if err != nil || result.(Device).Key != "" || result.(Device).Profile.X != 220 {
		t.Fatalf("saving profile: %v, %v", result, err)
	}
	state = "paused"
	if _, err := hub.Call("printer_profile", "one", args); err != nil {
		t.Fatalf("unchanged offset should not require an idle printer: %v", err)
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
	returned.Profile.X = 91
	if again.List()[0].Profile.X != 220 {
		t.Fatal("client must not be able to modify stored profile")
	}
	state = "standby"
	if _, err := again.Call("printer_profile", "one", []byte(`{"profile":null}`)); err != nil || again.List()[0].Profile != nil {
		t.Fatalf("remove profile: %v", err)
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
