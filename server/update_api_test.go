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
		name, bearer, password string
		want                   int
	}{
		{"no pairing", "", password, http.StatusUnauthorized},
		{"incorrect password", paired, "incorrect", http.StatusForbidden},
		{"authorized action", paired, password, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.NewReader(`{"action":"stage","password":"` + tc.password + `"}`)
			req := httptest.NewRequest(http.MethodPost, "/v1/update", body)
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
