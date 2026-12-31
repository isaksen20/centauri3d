package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOctoSlicerTestAndUploadOverTrustedTLS(t *testing.T) {
	a := &app{directory: t.TempDir(), usbRole: usbRole{Role: "node", Key: "internal-octoprint-key"}}
	a.octoSlicerListening.Store(true)

	access, err := a.changeOctoSlicer("create", "")
	if err != nil || !access.Enabled || access.Key == "" {
		t.Fatalf("could not create slicer access: %v", err)
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM([]byte(access.Certificate)) {
		t.Fatal("invalid certificate bundle")
	}
	// A separate lifecycle instance must use the same trust root.
	var restarted octoSlicerTLS
	cert, err := restarted.certificate(a.directory, net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "internal-octoprint-key" || r.Header.Get("Cookie") != "" {
			t.Error("gateway did not use its own upstream key")
		}
		switch r.URL.Path {
		case "/api/version":
			_, _ = io.WriteString(w, `{"api":"0.1","server":"2.0.3","text":"OctoPrint 2.0.3"}`)
		case "/api/files/local":
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			b, _ := io.ReadAll(file)
			if header.Filename != "slicer-test.gcode" || string(b) != "; simulated file" || r.FormValue("print") != "false" {
				t.Error("multipart upload changed on its way to OctoPrint")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"files":{"local":{"name":"slicer-test.gcode"}},"done":true}`)
		default:
			t.Error("unexpected route reached OctoPrint")
		}
	}))
	defer upstream.Close()
	origin, _ := url.Parse(upstream.URL)
	server := httptest.NewUnstartedServer(a.octoSlicerProxy(usbProxy(origin)))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca}}
	defer transport.CloseIdleConnections()
	c := &http.Client{Transport: transport}
	call := func(method, path, key, contentType string, body io.Reader, want int) {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("X-Api-Key", key)
		r.Header.Set("Content-Type", contentType)
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, res.StatusCode, want)
		}
	}
	call(http.MethodGet, "/api/version", access.Key, "", nil, http.StatusOK)
	call(http.MethodGet, "/api/version", "internal-octoprint-key", "", nil, http.StatusUnauthorized)
	call(http.MethodPost, "/api/printer/command", access.Key, "", nil, http.StatusNotFound)
	call(http.MethodGet, "/api/settings", access.Key, "", nil, http.StatusNotFound)
	call(http.MethodDelete, "/api/files/local/slicer-test.gcode", access.Key, "", nil, http.StatusNotFound)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("print", "false")
	file, err := form.CreateFormFile("file", "slicer-test.gcode")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(file, "; simulated file")
	_ = form.Close()
	call(http.MethodPost, "/api/files/local", access.Key, form.FormDataContentType(), &body, http.StatusCreated)
	replacement, err := a.changeOctoSlicer("create", "")
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "/api/version", access.Key, "", nil, http.StatusUnauthorized)
	call(http.MethodGet, "/api/version", replacement.Key, "", nil, http.StatusOK)
	if _, err := a.changeOctoSlicer("revoke", ""); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "/api/version", replacement.Key, "", nil, http.StatusNotFound)
}

func TestOctoSlicerSettingsRequiresSessionAndShowsNewKeyOnce(t *testing.T) {
	sessionKey := token(32)
	a := &app{directory: t.TempDir(), usbRole: usbRole{Role: "node", Key: "node-key"},
		browserSessions: map[string]browserSession{digest(sessionKey): {CSRF: "csrf-token", Expires: time.Now().Add(time.Hour)}}}
	a.octoSlicerListening.Store(true)
	request := func(method, path, csrf string, loggedIn bool) *httptest.ResponseRecorder {
		t.Helper()
		form := url.Values{"action": {"create"}, "csrf": {csrf}}
		req := httptest.NewRequest(method, "https://localhost:8554"+path, strings.NewReader(form.Encode()))
		req.RemoteAddr = "127.0.0.1:23456"
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(192, 168, 1, 44)}))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if loggedIn {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: sessionKey})
		}
		res := httptest.NewRecorder()
		a.adminRoutes().ServeHTTP(res, req)
		return res
	}
	const path = "/admin/octoprint-slicer"
	if response := request(http.MethodGet, path, "", false); response.Code != http.StatusSeeOther {
		t.Fatalf("unauthenticated request returned %d", response.Code)
	}
	if response := request(http.MethodPost, path, "wrong", true); response.Code != http.StatusForbidden || a.usbConfig().SlicerDigest != "" {
		t.Fatal("bad CSRF token created slicer access")
	}
	response := request(http.MethodPost, path, "csrf-token", true)
	html := response.Body.String()
	match := regexp.MustCompile(`id="octo-slicer-key" value="([\w-]{43})"`).FindStringSubmatch(html)
	if response.Code != http.StatusOK || len(match) != 2 || !strings.Contains(html, "https://192.168.1.44:8557") ||
		!strings.Contains(html, "Kopier API-nøkkel") || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("key creation page failed: %d", response.Code)
	}
	config, err := os.ReadFile(filepath.Join(a.directory, "usb-node.json"))
	if err != nil || bytes.Contains(config, []byte(match[1])) || a.usbConfig().SlicerDigest != digest(match[1]) {
		t.Fatal("slicer credentials were not stored as a digest")
	}
	if again := request(http.MethodGet, path, "", true); strings.Contains(again.Body.String(), match[1]) {
		t.Fatal("saved key was displayed again")
	}
	certificate := request(http.MethodGet, path+"?certificate=1", "", true)
	if certificate.Code != http.StatusOK || !strings.Contains(certificate.Body.String(), "BEGIN CERTIFICATE") ||
		strings.Contains(certificate.Body.String(), "PRIVATE KEY") {
		t.Fatal("certificate download did not return the public trust bundle")
	}
}

func TestOctoSlicerKeyDoesNotOutliveIssuingPeer(t *testing.T) {
	const peer = "paired-main"
	a := &app{directory: t.TempDir(),
		usbRole: usbRole{Role: "node", Key: "octoprint", Peers: map[string]usbPeer{peer: {Maintenance: true}}}}
	a.octoSlicerListening.Store(true)
	if _, err := a.changeOctoSlicer("create", "unknown"); err == nil {
		t.Fatal("a peer without maintenance permission created an API key")
	}
	if _, err := a.changeOctoSlicer("create", peer); err != nil || !a.usbConfig().octoSlicerKeyActive() {
		t.Fatalf("authorized peer could not create a key: %v", err)
	}
	if err := a.manageUSBPeer("maintenance-off", peer); err != nil {
		t.Fatal(err)
	}
	if a.usbConfig().SlicerDigest != "" || a.usbConfig().octoSlicerKeyActive() {
		t.Fatal("slicer access survived loss of the issuer's maintenance permission")
	}
	if err := a.manageUSBPeer("maintenance-on", peer); err != nil || a.usbConfig().octoSlicerKeyActive() {
		t.Fatal("a previously revoked key became valid again")
	}
}
