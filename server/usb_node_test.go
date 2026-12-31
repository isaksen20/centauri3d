package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"

	"centauri3d/internal/usbpair"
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

func TestUSBProfileRelayIsReadOnly(t *testing.T) {
	if !usbAPIAllowed(http.MethodGet, "/api/printerprofiles") {
		t.Fatal("reading OctoPrint printer profiles should be supported")
	}
	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
		if usbAPIAllowed(method, "/api/printerprofiles") || usbAPIAllowed(method, "/api/printerprofiles/test") {
			t.Fatalf("relay exposed %s for OctoPrint profiles", method)
		}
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

func TestUSBNodeShutdownRequiresSeparatePermission(t *testing.T) {
	const peerToken = "usb_" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	id := digest(peerToken)
	a := &app{directory: t.TempDir(), usbRole: usbRole{Role: "node", Peers: map[string]usbPeer{
		id: {Label: "Main server"},
	}}}
	if err := a.manageUSBPeer("shutdown-on", id); err == nil {
		t.Fatal("enabled shutdown without granting maintenance access first")
	}
	if err := a.manageUSBPeer("maintenance-on", id); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/node/maintenance/shutdown", nil)
	req.Header.Set("Authorization", "Bearer "+peerToken)
	w := httptest.NewRecorder()
	a.nodeMaintenance(w, req, a.usbConfig(), "/maintenance/shutdown")
	if w.Code != http.StatusForbidden {
		t.Fatalf("maintenance alone allowed shutdown: HTTP %d", w.Code)
	}
	if err := a.manageUSBPeer("shutdown-on", id); err != nil || !a.usbConfig().Peers[id].Shutdown {
		t.Fatalf("shutdown permission was not set: %v", err)
	}
	if err := a.manageUSBPeer("maintenance-off", id); err != nil || a.usbConfig().Peers[id].Shutdown {
		t.Fatalf("shutdown permission survived removing maintenance: %v", err)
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

func TestUSBPeerNeedsLocalApprovalAndCanBeRevoked(t *testing.T) {
	a := &app{directory: t.TempDir(), usbRole: usbRole{Role: "node", Key: "internal-octo-key"}}
	a.usbReady.Store(true)
	var forwardedKey string
	handler := a.usbEdge(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwardedKey = r.Header.Get("X-Api-Key")
		w.WriteHeader(http.StatusNoContent)
	}))
	secret := usbpair.Secret()
	request := func(path, peer, token string, payload any) *httptest.ResponseRecorder {
		var payloadBytes []byte
		if payload != nil {
			payloadBytes, _ = json.Marshal(payload)
		}
		req := httptest.NewRequest(http.MethodPost, "https://localhost:8555"+path, bytes.NewReader(payloadBytes))
		req.RemoteAddr = peer
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	first := request("/node/pair", "127.0.0.1:12345", "", usbpair.Request{Label: "Master", Secret: secret})
	var pair usbpair.Reply
	if first.Code != http.StatusCreated || json.Unmarshal(first.Body.Bytes(), &pair) != nil || pair.State != usbpair.Pending {
		t.Fatalf("start pairing: HTTP %d", first.Code)
	}
	poll := func(peer, key string) (int, usbpair.Reply) {
		res := request("/node/pair/status", peer, "", usbpair.Request{ID: pair.ID, Secret: key})
		var response usbpair.Reply
		_ = json.Unmarshal(res.Body.Bytes(), &response)
		return res.Code, response
	}
	if code, pending := poll("127.0.0.1:10000", secret); code != http.StatusOK || pending.Token != "" {
		t.Fatalf("unexpected token before approval, HTTP %d", code)
	}
	if err := a.manageUSBPeer("approve", pair.ID); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []struct{ ip, secret string }{{"127.0.0.2:10000", secret}, {"127.0.0.1:10000", usbpair.Secret()}} {
		if code, resp := poll(wrong.ip, wrong.secret); code != http.StatusNotFound || resp.Token != "" {
			t.Fatalf("unrelated client received pairing result, HTTP %d", code)
		}
	}
	if len(a.usbConfig().Peers) != 0 {
		t.Fatal("issued token before the legitimate client claimed it")
	}
	code, approved := poll("127.0.0.1:10000", secret)
	if code != http.StatusOK || !usbpair.ValidToken(approved.Token) || approved.Token == "internal-octo-key" {
		t.Fatal("did not issue node-scoped authorization")
	}
	if code, retried := poll("127.0.0.1:10000", secret); code != http.StatusOK || retried.Token != approved.Token {
		t.Fatal("retry changed authorization")
	}
	var disk usbRole
	if err := readJSONFile(filepath.Join(a.directory, "usb-node.json"), &disk); err != nil || disk.Peers[digest(approved.Token)].Label != "Master" {
		t.Fatal("did not persist approved client")
	}
	res := request("/node/api/job", "127.0.0.1:10000", approved.Token, nil)
	if res.Code != http.StatusNoContent || forwardedKey != "internal-octo-key" {
		t.Fatal("did not forward the locally owned OctoPrint key")
	}
	if err := a.manageUSBPeer("revoke", digest(approved.Token)); err != nil {
		t.Fatal(err)
	}
	if rec := request("/node/api/job", "127.0.0.1:10000", approved.Token, nil); rec.Code != http.StatusNotFound {
		t.Fatal("revoked client retained printer access")
	}
	if _, revoked := poll("127.0.0.1:10000", secret); revoked.Token != "" {
		t.Fatal("pairing retry restored revoked access")
	}
}

func TestUSBVideoUsesOnlyFixedReadOnlyEndpoints(t *testing.T) {
	a := &app{cameraSlots: make(chan struct{}, 1)}
	allowed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" || r.URL.RawQuery != "" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Fatalf("unexpected video request path %q or forwarded credentials", r.URL.String())
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, tc := range []struct {
		method, action string
		status         int
	}{
		{http.MethodGet, "stream", http.StatusNoContent},
		{http.MethodGet, "../api/settings", http.StatusNotFound},
		{http.MethodPost, "stream", http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, "https://localhost:8555/node/camera/stream?test=1", nil)
		req.Header.Set("Authorization", "Bearer node-key")
		req.Header.Set("Cookie", "token=one")
		req.Header.Set("X-Api-Key", "test-key")
		res := httptest.NewRecorder()
		a.serveUSBVideo(res, req, allowed, tc.action, func() bool { return true })
		if res.Code != tc.status {
			t.Fatalf("video request got %d, want %d", res.Code, tc.status)
		}
	}
}
