package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestSelectingUSBNodeOpensSetupOnce(t *testing.T) {
	const admin = "1234567890123456789012345678901234567890123"
	a := &app{
		directory: t.TempDir(), usbAvailable: true,
		browserSessions: map[string]browserSession{
			digest(admin): {CSRF: "test-token", Expires: time.Now().Add(time.Hour)},
		},
	}
	for _, tc := range []struct {
		form string
		want int
	}{
		{"csrf=test-token&role=node", http.StatusSeeOther},
		{"csrf=test-token&role=node&key=example", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://192.168.1.148:8554/admin/usb", strings.NewReader(tc.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: adminCookie, Value: admin})
		res := httptest.NewRecorder()
		a.usbSetup(res, req)
		if res.Code != tc.want {
			t.Fatalf("setup got HTTP %d, want %d", res.Code, tc.want)
		}
		if tc.want == http.StatusSeeOther && res.Header().Get("Location") != "https://192.168.1.148:8555/admin/usb/open" {
			t.Fatalf("unexpected USB setup link %q", res.Header().Get("Location"))
		}
	}
	if a.usbConfig().Key != "example" {
		t.Fatal("API key was not saved")
	}
}
