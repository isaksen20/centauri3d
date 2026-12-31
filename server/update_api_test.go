package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServerUpdateActionsRequirePairingAndAdministratorPassword(t *testing.T) {
	const password = "test-updater-password"
	paired := token(32)
	a := &app{credentials: newCredentials("admin", password), limit: make(map[string]quota),
		sessions: map[string]session{digest(paired): {Expires: time.Now().Add(time.Hour)}}}
	for _, tc := range []struct {
		name, path, action, bearer, password string
		want                                 int
	}{
		{"no pairing", "/v1/update", "stage", "", password, http.StatusUnauthorized},
		{"incorrect password", "/v1/update", "stage", paired, "incorrect", http.StatusForbidden},
		{"authorized action", "/v1/update", "stage", paired, password, http.StatusServiceUnavailable},
		{"server shutdown with incorrect password", "/v1/update", "shutdown", paired, "incorrect", http.StatusForbidden},
		{"node reboot without pairing", "/v1/update/node?id=usb-node", "reboot", "", password, http.StatusUnauthorized},
		{"node shutdown with incorrect password", "/v1/update/node?id=usb-node", "shutdown", paired, "incorrect", http.StatusForbidden},
		{"node activate with incorrect password", "/v1/update/node?id=usb-node", "activate", paired, "incorrect", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.NewReader(`{"action":"` + tc.action + `","password":"` + tc.password + `"}`)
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
