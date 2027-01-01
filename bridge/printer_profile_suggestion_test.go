package bridge

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestProfileSuggestionUsesMoonrakerWithoutSaving(t *testing.T) {
	fakeLAN(t, func(r *http.Request) (int, string) {
		if r.Method != http.MethodGet || r.URL.Path != "/printer/objects/query" ||
			r.URL.Query().Get("toolhead") != "axis_minimum,axis_maximum" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		return 200, `{"result":{"status":{
		  "toolhead":{"axis_minimum":[-2,0,0,0],"axis_maximum":[250,215,260,0]},
		  "configfile":{"settings":{"printer":{"kinematics":"corexy"},"extruder":{"nozzle_diameter":0.4,"max_temp":300},"heater_bed":{"max_temp":120}}}
		}}}`
	})
	hub, _ := NewHub("")
	hub.printers["m"] = &Printer{Device: Device{ID: "m", Kind: "moonraker", Address: "192.168.1.2:7125"}}
	raw, err := hub.Call("printer_profile_suggest", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	suggestion := raw.(profileSuggestion)
	if suggestion.Source != "moonraker" || suggestion.Fields["x"] != 252.0 || suggestion.Fields["nozzle"] != 0.4 ||
		suggestion.Fields["heated_bed"] != true || suggestion.Fields["origin"] != nil || hub.List()[0].Profile != nil {
		t.Fatalf("invalid or persisted suggestion: %+v", suggestion)
	}
	limits, ok := suggestion.Fields["limits"].(map[string]float64)
	if zero, present := limits["z_min"]; !ok || !present || zero != 0 ||
		limits["x_min"] != -2 || limits["x_max"] != 250 || limits["nozzle_max"] != 300 || limits["bed_max"] != 120 {
		t.Fatalf("wrong Moonraker reference limits: %+v", limits)
	}
	if _, present := limits["chamber_max"]; present {
		t.Fatal("suggestion guessed a chamber heater")
	}
}

func TestMoonProfileSuggestionDoesNotGuessDimensionsOrNozzle(t *testing.T) {
	var status Object
	if err := json.Unmarshal([]byte(`{
	  "toolhead":{"axis_minimum":[-20,0,0],"axis_maximum":[null,200,240]},
	  "configfile":{"settings":{"printer":{"kinematics":"cartesian"},
	      "extruder":{"nozzle_diameter":0.4,"max_temp":300},"extruder1":{"nozzle_diameter":0.6,"max_temp":270}}}
	}`), &status); err != nil {
		t.Fatal(err)
	}
	fields := moonProfileSuggestion(status)
	if fields["x"] != nil || fields["nozzle"] != nil || fields["extruders"] != 2 {
		t.Fatalf("unexpected incomplete profile: %v", fields)
	}
	limits := fields["limits"].(map[string]float64)
	if _, present := limits["x_min"]; present {
		t.Fatal("suggestion accepted incomplete X range")
	}
	if _, present := limits["nozzle_max"]; present {
		t.Fatal("suggestion merged different nozzle limits")
	}
}

func TestOctoProfileSuggestionUsesOnlyCurrentProfile(t *testing.T) {
	var profiles Object
	if err := json.Unmarshal([]byte(`{
	  "_default":{"id":"_default","default":true,"current":false,"model":"Generic RepRap Printer"},
	  "chosen":{"id":"chosen","current":true,"model":"Test Delta","volume":{"width":220,"height":300,
	      "formFactor":"circular","origin":"center"},"extruder":{"count":1,"nozzleDiameter":0.4},"heatedBed":false}
	}`), &profiles); err != nil {
		t.Fatal(err)
	}
	fields := octoProfileSuggestion(profiles)
	if fields["shape"] != "circle" || fields["x"] != 220.0 || fields["y"] != 220.0 || fields["heated_bed"] != false ||
		fields["model"] != "Test Delta" {
		t.Fatalf("wrong OctoPrint profile: %v", fields)
	}
	obj(profiles["chosen"])["current"] = false
	obj(profiles["_default"])["current"] = true
	if fields := octoProfileSuggestion(profiles); len(fields) != 0 {
		t.Fatalf("factory template should not suggest physical dimensions: %v", fields)
	}
}

func TestCC1ProfileDimensionsUseVerifiedModelSpecifications(t *testing.T) {
	source, fields := elegooProfileSuggestion("Centauri Carbon")
	if source != "elegoo_cc1_specs" || fields["x"] != 256.0 || fields["y"] != 256.0 || fields["z"] != 256.0 ||
		fields["nozzle"] != nil {
		t.Fatalf("incorrect CC1 profile: %s %v", source, fields)
	}
	source, fields = elegooProfileSuggestion("Centauri Carbon 2")
	if source != "cc1" || fields["x"] != nil || fields["model"] != "Centauri Carbon 2" {
		t.Fatalf("model specifications used for another model: %s %v", source, fields)
	}
}
