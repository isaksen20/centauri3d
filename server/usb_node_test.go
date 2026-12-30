package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUSBNodeAllowsOnlyEnrolledKeyAndPrinterAPI(t *testing.T) {
	a := &app{usbRole: usbRole{Role: "node", Key: "node-key"}}
	var path string
	handler := a.usbEdge(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, test := range []struct {
		path, key string
		status    int
	}{
		{"/node/api/job", "node-key", http.StatusNoContent},
		{"/node/api/job", "", http.StatusNotFound},
		{"/node/api/job", "other-key", http.StatusNotFound},
		{"/node/api/settings", "node-key", http.StatusNotFound},
		{"/node/api/files/local/%2e%2e/%2e%2e/settings", "node-key", http.StatusNotFound},
		{"/", "", http.StatusUnauthorized},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://localhost:8555"+test.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Api-Key", test.key)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status {
			t.Fatalf("%s: got HTTP %d, want %d", test.path, res.Code, test.status)
		}
	}
	if path != "/api/job" {
		t.Fatalf("proxy path = %s", path)
	}
	a.usbRole.Role = "main"
	req := httptest.NewRequest(http.MethodGet, "https://localhost:8555/node/api/job", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Api-Key", "node-key")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("a main server published a USB node: HTTP %d", res.Code)
	}
}

func TestSerialPortMustBeUSB(t *testing.T) {
	for _, port := range []string{"/dev/ttyACM0", "/dev/ttyUSB12", "/dev/serial/by-id/test", "/dev/serial/by-path/test"} {
		if !isUSBPort(port) {
			t.Errorf("did not identify USB port %s", port)
		}
	}
	for _, port := range []string{"AUTO", "VIRTUAL", "/dev/ttyS0", "socket://remote:5000", "/dev/ttyUSB", "/dev/serial/by-id/../test"} {
		if isUSBPort(port) {
			t.Errorf("identified non-USB port %s as USB", port)
		}
	}
}
