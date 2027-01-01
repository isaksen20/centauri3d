package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"centauri3d/bridge"
)

func TestUpdateActionsUsePairingAndPowerRequiresPassword(t *testing.T) {
	const password = "test-updater-password"
	paired := token(32)
	hub, err := bridge.NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{hub: hub, credentials: newCredentials("admin", password), limit: make(map[string]quota),
		sessions: map[string]session{digest(paired): {Expires: time.Now().Add(time.Hour)}}}
	for _, tc := range []struct {
		name, path, action, bearer, password string
		want                                 int
	}{
		{"no pairing", "/v1/update", "stage", "", password, http.StatusUnauthorized},
		{"no pairing for apt", "/v1/update", "apt-upgrade", "", "", http.StatusUnauthorized},
		{"apt action is local to the paired server", "/v1/update/node?id=usb-node", "apt-upgrade", paired, "", http.StatusBadRequest},
		{"paired with legacy password field", "/v1/update", "stage", paired, "unused", http.StatusServiceUnavailable},
		{"paired without password", "/v1/update", "stage", paired, "", http.StatusServiceUnavailable},
		{"server shutdown with incorrect password", "/v1/update", "shutdown", paired, "incorrect", http.StatusForbidden},
		{"node reboot without pairing", "/v1/update/node?id=usb-node", "reboot", "", password, http.StatusUnauthorized},
		{"node shutdown with incorrect password", "/v1/update/node?id=usb-node", "shutdown", paired, "incorrect", http.StatusForbidden},
		{"node activate without password checks for the node", "/v1/update/node?id=usb-node", "activate", paired, "", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := `{"action":"` + tc.action + `"}`
			if tc.password != "" {
				payload = `{"action":"` + tc.action + `","password":"` + tc.password + `"}`
			}
			body := strings.NewReader(payload)
			req := httptest.NewRequest(http.MethodPost, tc.path, body)
			if tc.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
