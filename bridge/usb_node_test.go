package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUSBNodeTLSChecksEnrolledFingerprint(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	sum := sha256.Sum256(server.Certificate().Raw)
	for _, test := range []struct {
		pin []byte
		ok  bool
	}{{sum[:], true}, {make([]byte, sha256.Size), false}} {
		client := &http.Client{Transport: usbNodeTransport(test.pin)}
		response, err := client.Get(server.URL)
		if response != nil {
			response.Body.Close()
		}
		client.CloseIdleConnections()
		if (err == nil) != test.ok {
			t.Fatalf("request ok=%t, error=%v", test.ok, err)
		}
	}
}

func TestMarlinEndpointRequiresLocalEngineOrSecureNode(t *testing.T) {
	fingerprint := hex.EncodeToString(make([]byte, sha256.Size))
	for _, test := range []struct {
		address, fingerprint string
		ok                   bool
	}{
		{"http://127.0.0.1:5000", "", true},
		{"https://192.168.1.20:8555", fingerprint, true},
		{"https://192.168.1.20:8555", "", false},
		{"http://192.168.1.20:5000", "", false},
		{"https://192.168.1.20:443", fingerprint, false},
		{"https://1.1.1.1:8555", fingerprint, false},
	} {
		err := validate(Device{Kind: "marlin", Address: test.address, Key: "test", Fingerprint: test.fingerprint})
		if (err == nil) != test.ok {
			t.Fatalf("%s: expected ok=%t, got %v", test.address, test.ok, err)
		}
	}
}

func TestLocalMoonrakerEndpointIsExplicit(t *testing.T) {
	for _, addr := range []string{"http://127.0.0.1:5000", "http://localhost:7125", "http://127.0.0.1:80"} {
		if err := validate(Device{Kind: "moonraker", Address: addr}); err == nil {
			t.Fatalf("allowed unintended local endpoint %s", addr)
		}
	}
	if err := validate(Device{Kind: "moonraker", Address: localMoonrakerAddress}); err != nil {
		t.Fatal(err)
	}
}

func TestDetectLocalMoonrakerUsesOnlyServerInfo(t *testing.T) {
	original := mediaHTTP
	t.Cleanup(func() { mediaHTTP = original })
	for _, test := range []struct {
		body string
		ok   bool
	}{
		{`{"result":{"klippy_state":"ready"}}`, true},
		{`{"result":{"klippy_state":"disconnected"}}`, true},
		{`{"result":{"klippy_state":42}}`, false},
		{`{"text":"OctoPrint"}`, false},
	} {
		mediaHTTP = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.String() != localMoonrakerAddress+"/server/info" || r.Header.Get("X-Api-Key") != "custom-key" {
				t.Fatalf("unexpected local Moonraker probe: %s %s", r.Method, r.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(test.body))}, nil
		})}
		device, err := detect(localMoonrakerAddress, "custom-key")
		if (err == nil) != test.ok {
			t.Fatalf("expected successful probe=%t, got %v", test.ok, err)
		}
		if test.ok && (device.Kind != "moonraker" || device.Address != localMoonrakerAddress || device.Key != "custom-key") {
			t.Fatalf("wrong local Moonraker device: %#v", device)
		}
	}
}

func TestLocalMoonrakerUsesExistingAdapter(t *testing.T) {
	fakeLAN(t, func(r *http.Request) (int, string) {
		if r.URL.Host != "127.0.0.1:7125" || r.Header.Get("X-Api-Key") != "local-key" {
			t.Fatal("Moonraker request did not stay on the configured local service")
		}
		switch r.URL.Path {
		case "/server/info":
			return http.StatusOK, `{"result":{"klippy_state":"ready"}}`
		case "/printer/objects/list":
			return http.StatusOK, `{"result":{"objects":["extruder","print_stats"]}}`
		case "/printer/objects/query":
			return http.StatusOK, `{"result":{"status":{"extruder":{"temperature":23,"target":0},"print_stats":{"state":"standby"}}}}`
		}
		t.Fatalf("Unexpected Moonraker request: %s", r.URL.Path)
		return http.StatusNotFound, ""
	})
	h, err := NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	d, err := h.Add(Device{Kind: "moonraker", Address: localMoonrakerAddress, Key: "local-key"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := h.Call("status", d.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	status := raw.(Object)
	if status["state"] != "idle" || obj(status["temps"])["Dyse"] == nil {
		t.Fatalf("Klipper status incomplete: %#v", status)
	}
}
