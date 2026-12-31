package main

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"centauri3d/bridge"
)

func TestFirstRunSetup(t *testing.T) {
	dir := t.TempDir()
	code := token(24)
	pending := newCredentials("", code)
	pending.Setup = true
	path := filepath.Join(dir, "credentials.json")
	if err := writeJSONFile(path, pending); err != nil {
		t.Fatal(err)
	}
	hub, err := bridge.NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		hub: hub, directory: dir, credentials: pending,
		browserSessions: make(map[string]browserSession),
		limit:           make(map[string]quota),
		pairSlots:       make(chan struct{}, 2),
	}
	handler := a.adminRoutes()
	request := func(method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://localhost:8554"+path, strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/admin", nil, nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "Sett opp Centauri3D") || strings.Contains(w.Body.String(), code) {
		t.Fatalf("expected first-run form without setup secret: %d", w.Code)
	}
	if validCredentials(pending, "", code) {
		t.Fatal("setup code was accepted as an app password")
	}
	form := url.Values{"setup_code": {token(24)}, "user": {" operator "}, "password": {"chosen-printer-password"}, "repeat": {"chosen-printer-password"}}
	if w := request("POST", "/admin/setup", form, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code returned %d", w.Code)
	}
	form.Set("setup_code", code)
	form.Set("repeat", "mismatch")
	if w := request("POST", "/admin/setup", form, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("mismatched passwords returned %d", w.Code)
	}
	form.Set("repeat", form.Get("password"))
	w := request("POST", "/admin/setup", form, nil)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusSeeOther || len(cookies) != 1 {
		t.Fatalf("setup did not start a browser session: %d", w.Code)
	}
	if w := request("GET", "/admin", nil, cookies[0]); !strings.Contains(w.Body.String(), "KONTROLLPANEL") {
		t.Fatal("wizard did not grant access to the dashboard")
	}
	if w.Header().Get("Location") != "/admin/control" {
		t.Fatal("first-run account setup did not continue to Control")
	}
	wizard := request("GET", "/admin/control?view=touch", nil, cookies[0])
	if wizard.Code != http.StatusOK || !strings.Contains(wizard.Body.String(), "Trinn 2 av 2") {
		t.Fatalf("expected printer setup in touch mode: %d", wizard.Code)
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(wizard.Body.String())
	if len(csrf) != 2 {
		t.Fatal("printer setup rendered without CSRF token")
	}
	if denied := request("POST", "/admin/control/setup", url.Values{"csrf": {"invalid"}}, cookies[0]); denied.Code != http.StatusForbidden {
		t.Fatalf("wizard accepted invalid CSRF token: %d", denied.Code)
	}
	done := request("POST", "/admin/control/setup", url.Values{"view": {"touch"}, "csrf": {csrf[1]}}, cookies[0])
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/admin/control?view=touch" {
		t.Fatalf("wizard did not complete in touch mode: %d %s", done.Code, done.Header().Get("Location"))
	}
	if panel := request("GET", "/admin/control?view=touch", nil, cookies[0]); panel.Code != http.StatusOK ||
		!strings.Contains(panel.Body.String(), `data-view="touch"`) || strings.Contains(panel.Body.String(), "Trinn 2 av 2") {
		t.Fatalf("expected touch panel after wizard: %d", panel.Code)
	}
	if denied := request("GET", "/admin/control/data/status", nil, nil); denied.Code != http.StatusUnauthorized {
		t.Fatalf("Control data can be read without a session: %d", denied.Code)
	}
	if denied := request("POST", "/admin/control/action", nil, cookies[0]); denied.Code != http.StatusForbidden {
		t.Fatalf("Control action accepted missing CSRF header: %d", denied.Code)
	}
	form.Set("user", "other")
	request("POST", "/admin/setup", form, nil)
	var saved credentials
	if err := readJSONFile(path, &saved); err != nil || saved.Setup || saved.ControlSetup ||
		!validCredentials(saved, "operator", form.Get("password")) || validCredentials(saved, "other", form.Get("password")) {
		t.Fatalf("setup was not persisted or could be replayed: %v", err)
	}
}

func TestAdminLoginPairingAndSettings(t *testing.T) {
	dir := t.TempDir()
	if err := initServer(dir, "admin"); err != nil {
		t.Fatal(err)
	}
	salt := random(16)
	hub, err := bridge.NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{hub: hub, directory: dir, credentials: credentials{User: "admin", Salt: salt, Hash: passwordHash("test-admin-password", salt)},
		settings: adminSettings{Name: "Centauri3D", Discovery: true}, started: time.Now(), apiPort: "8553", apiBindHost: "127.0.0.1",
		sessions:        map[string]session{"a0112233445566778899": {Expires: time.Now().Add(time.Hour)}},
		browserSessions: make(map[string]browserSession), limit: make(map[string]quota), pairSlots: make(chan struct{}, 2)}
	server := httptest.NewTLSServer(a.adminRoutes())
	defer server.Close()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	page := func(method, path string, form url.Values, origin string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		if method == "POST" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(data)
	}
	if status, body := page("GET", "/admin", nil, ""); status != 200 || !strings.Contains(body, "Logg inn") {
		t.Fatalf("expected login: %d", status)
	}
	if status, _ := page("POST", "/admin/login", url.Values{"user": {"admin"}, "password": {"wrong"}}, ""); status != 401 {
		t.Fatalf("invalid password returned %d", status)
	}
	status, body := page("POST", "/admin/login", url.Values{"user": {"admin"}, "password": {"test-admin-password"}}, server.URL)
	match := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)
	if status != 200 || len(match) != 2 {
		t.Fatalf("missing authenticated page: %d", status)
	}
	csrf := match[1]
	if status, _ := page("POST", "/admin/action", url.Values{"action": {"settings"}}, server.URL); status != 403 {
		t.Fatalf("missing CSRF returned %d", status)
	}
	if status, _ := page("POST", "/admin/action", url.Values{"csrf": {csrf}, "action": {"settings"}}, "https://unrelated.example"); status != 403 {
		t.Fatalf("cross-origin POST returned %d", status)
	}
	if status, body := page("POST", "/admin/action", url.Values{"csrf": {csrf}, "action": {"invite"}, "address": {"192.168.1.30:8553"}}, server.URL); status != 200 || !strings.Contains(body, "data:image/png;base64,") || !strings.Contains(body, "centauri3d://pair?") {
		t.Fatalf("missing pairing QR: %d", status)
	}
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(probe.Addr().String())
	probe.Close()
	network := url.Values{"action": {"network-settings"}, "api_port": {port}, "https_address": {"https://verksted.local:8554/"}}
	if status, _ := page("POST", "/admin/action", network, server.URL); status != 403 {
		t.Fatalf("network settings accepted missing CSRF: %d", status)
	}
	network.Set("csrf", csrf)
	if status, body := page("POST", "/admin/action", network, server.URL); status != 200 || !strings.Contains(body, "venter på omstart") {
		t.Fatalf("missing network restart notice: %d", status)
	}
	if status, _ := page("POST", "/admin/action", url.Values{"csrf": {csrf}, "action": {"settings"}, "name": {"Verksted"}}, server.URL); status != 200 {
		t.Fatal(status)
	}
	var settings adminSettings
	if err := readJSONFile(filepath.Join(dir, "server-settings.json"), &settings); err != nil || settings.Name != "Verksted" || settings.Discovery ||
		settings.APIPort != port || settings.PanelHost != "verksted.local" {
		t.Fatalf("settings not persisted: %#v %v", settings, err)
	}
	if status, _ := page("POST", "/admin/action", url.Values{"csrf": {csrf}, "action": {"revoke"}, "confirm": {"on"}, "id": {"a0112233445566778899"}}, server.URL); status != 200 || len(a.sessions) != 0 {
		t.Fatalf("pairing was not removed: %d", status)
	}
	if status, _ := page("POST", "/admin/action", url.Values{"csrf": {csrf}, "action": {"password"}, "user": {"operator"}, "current": {"test-admin-password"}, "password": {"another-test-password"}, "repeat": {"another-test-password"}}, server.URL); status != 200 {
		t.Fatal(status)
	}
	if _, body := page("GET", "/admin", nil, ""); !strings.Contains(body, "Logg inn") {
		t.Fatal("password change did not end browser session")
	}
	if status, _ := page("POST", "/admin/login", url.Values{"user": {"operator"}, "password": {"another-test-password"}}, server.URL); status != 200 {
		t.Fatalf("new credentials rejected: %d", status)
	}
}

func TestAdminLocalOnlyAndSeparateFromPrinterAPI(t *testing.T) {
	a := &app{}
	request := httptest.NewRequest("GET", "https://centauri3d.local:8554/admin", nil)
	request.RemoteAddr = "198.51.100.12:46723"
	out := httptest.NewRecorder()
	a.adminRoutes().ServeHTTP(out, request)
	if out.Code != 404 {
		t.Fatalf("remote request returned %d", out.Code)
	}
	out = httptest.NewRecorder()
	a.routes().ServeHTTP(out, request)
	if out.Code != 404 {
		t.Fatalf("public API serves admin: %d", out.Code)
	}
}

func TestFailureSettingsShowsInstallationErrorAtPrinter(t *testing.T) {
	dir := t.TempDir()
	devices := filepath.Join(dir, "printers.json")
	if err := writeJSONFile(devices, []bridge.Device{{ID: "first", Name: "Verksted", Kind: "cc1", Address: "192.168.1.110"}}); err != nil {
		t.Fatal(err)
	}
	hub, err := bridge.NewHub(devices)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newFailureMonitor(dir)
	if err != nil {
		t.Fatal(err)
	}
	ready := false
	m.ready = func() bool { return ready }
	secret := token(32)
	a := &app{hub: hub, directory: dir, failure: m,
		browserSessions: map[string]browserSession{digest(secret): {CSRF: "valid", Expires: time.Now().Add(time.Hour)}}}
	handler := a.adminRoutes()
	form := url.Values{"csrf": {"valid"}, "action": {"failure-settings"}, "id": {"first"}, "enabled": {"on"},
		"mode": {"notify"}, "crop": {"center"}, "interval": {"60"}, "pause_threshold": {"80"}, "immediate_threshold": {"97"}}
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://localhost:8554/admin/action", strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: secret})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := request()
	_, section, ok := strings.Cut(w.Body.String(), `id="failure-settings"`)
	if w.Code != http.StatusUnprocessableEntity || !ok ||
		!strings.Contains(section, "og åpne innstillingene på nytt") ||
		!strings.Contains(section, `name="enabled" disabled`) || m.configuration("first").Enabled {
		t.Fatalf("missing inline error for unavailable runtime: %d", w.Code)
	}
	ready = true
	w = request()
	_, section, _ = strings.Cut(w.Body.String(), `id="failure-settings"`)
	if w.Code != http.StatusOK || !strings.Contains(section, "Feiloppdagelse er oppdatert.") ||
		!strings.Contains(section, `name="enabled" checked`) || !m.configuration("first").Enabled {
		t.Fatalf("activation not confirmed below the correct heading: %d", w.Code)
	}
}
