package bridge

import (
	"net/http"
	"strings"
	"testing"
)

func TestRepRapFirmwareMonitorAndSessionRenewal(t *testing.T) {
	logins := 0
	fakeLAN(t, func(r *http.Request) (int, string) {
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected write request: %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Path == "/rr_connect" {
			logins++
			if r.URL.Query().Get("sessionKey") != "yes" || r.URL.Query().Get("password") != "fixture password" {
				t.Fatal("RepRapFirmware must request a separate authenticated session")
			}
			if logins == 1 {
				return 200, `{"err":0,"sessionKey":21}`
			}
			return 200, `{"err":0,"sessionKey":22}`
		}
		if r.URL.Query().Has("password") || r.Header.Get("X-Api-Key") != "" {
			t.Fatal("sent printer password outside the login request")
		}
		if r.Header.Get("X-Session-Key") == "21" {
			return 401, ""
		}
		if r.Header.Get("X-Session-Key") != "22" {
			t.Fatal("missing RepRapFirmware session header")
		}
		switch r.URL.Path {
		case "/rr_model":
			switch r.URL.Query().Get("key") {
			case "state":
				return 200, `{"key":"state","result":{"status":"processing"}}`
			case "job":
				return 200, `{"key":"job","result":{"file":{"fileName":"0:/gcodes/sample.gcode","size":200},"filePosition":50,"duration":60,"timesLeft":{"file":180}}}`
			case "heat":
				return 200, `{"key":"heat","result":{"bedHeaterMapping":[[0]],"heaters":[{"current":56,"active":60,"state":"active"}]}}`
			}
		case "/rr_filelist":
			if r.URL.Query().Get("dir") != "0:/gcodes" {
				t.Fatal("unexpected files directory")
			}
			if r.URL.Query().Get("first") == "0" {
				return 200, `{"err":0,"next":2,"files":[{"type":"d","name":"folder.gcode"},{"type":"f","name":"sample.gcode","size":200}]}`
			}
			if r.URL.Query().Get("first") == "2" {
				return 200, `{"err":0,"next":0,"files":[{"type":"f","name":"second.gco","size":10}]}`
			}
		}
		t.Fatalf("unexpected RepRapFirmware request: %s %s", r.Method, r.URL.Path)
		return 404, ""
	})
	hub, _ := NewHub("")
	d, err := hub.Add(Device{Kind: "reprap", Address: "192.168.1.2", Key: "fixture password"})
	if err != nil || d.Name != "RepRapFirmware" || d.Key != "" {
		t.Fatalf("registering RepRapFirmware: %+v %v", d, err)
	}
	result, err := hub.Call("status", d.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	status := result.(Object)
	caps := obj(status["caps"])
	if status["state"] != "printing" || status["filename"] != "sample.gcode" || status["progress"] != 25.0 ||
		status["remaining"] != 180.0 || caps["readOnly"] != true || caps["upload"] != false ||
		caps["printControl"] == true || obj(obj(status["temps"])["Byggeplate"])["target"] != 60.0 {
		t.Fatalf("unexpected RepRapFirmware snapshot: %+v", status)
	}
	result, err = hub.Call("files", d.ID, nil)
	if err != nil || len(result.([]Object)) != 2 || logins != 2 {
		t.Fatalf("RepRapFirmware files or session reuse: %+v %v, logins %d", result, err, logins)
	}
	if _, err := hub.Call("action", d.ID, []byte(`{"command":"pause"}`)); err == nil {
		t.Fatal("read-only adapter accepted pause")
	}
}

func TestRepRapFirmwareRequiresSeparateSession(t *testing.T) {
	fakeLAN(t, func(r *http.Request) (int, string) {
		if r.URL.Path != "/rr_connect" {
			t.Fatalf("used legacy IP-based session at %s", r.URL.Path)
		}
		return 200, `{"err":0}`
	})
	hub, _ := NewHub("")
	_, err := hub.Probe(Device{Kind: "reprap", Address: "192.168.1.2"})
	if err == nil || !strings.Contains(err.Error(), "3.5") {
		t.Fatalf("accepted device without a separate session: %v", err)
	}
}
