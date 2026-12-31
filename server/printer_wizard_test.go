package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"centauri3d/bridge"
)

func TestPrinterWizardUsesSessionAndDoesNotRegisterDuringTest(t *testing.T) {
	hub, err := bridge.NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	key := token(32)
	a := &app{hub: hub, discovery: make(chan struct{}, 1),
		browserSessions: map[string]browserSession{digest(key): {CSRF: "csrf", Expires: time.Now().Add(time.Hour)}}}
	routes := a.adminRoutes()
	form := url.Values{"kind": {"marlin"}, "address": {"192.168.1.148"}}
	for _, tc := range []struct {
		cookie, csrf string
		want         int
	}{
		{"", "", http.StatusUnauthorized},
		{key, "wrong", http.StatusForbidden},
		{key, "csrf", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://localhost/admin/control/printer-test", strings.NewReader(form.Encode()))
		req.RemoteAddr = "127.0.0.1:12567"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Centauri3D-CSRF", tc.csrf)
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: tc.cookie})
		}
		response := httptest.NewRecorder()
		routes.ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Fatalf("response %d, want %d: %s", response.Code, tc.want, response.Body.String())
		}
		if tc.want == http.StatusOK {
			var data bridge.Object
			if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil || data["pairing_required"] != true || len(hub.List()) != 0 {
				t.Fatalf("probe must leave printers unchanged and indicate pairing, got %v (%v)", data, err)
			}
		}
	}
}
