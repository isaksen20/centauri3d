package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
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
