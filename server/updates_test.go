package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpdateStageRequiresAdminAndCSRF(t *testing.T) {
	cookie := token(32)
	a := &app{browserSessions: map[string]browserSession{
		digest(cookie): {CSRF: "valid-csrf", Expires: time.Now().Add(time.Hour)},
	}}
	handler := a.adminRoutes()
	for _, test := range []struct {
		method, path, form string
		authed             bool
		status             int
	}{
		{"GET", "/admin/updates/stage", "", false, http.StatusUnauthorized},
		{"GET", "/admin/updates/staged-package", "", false, http.StatusUnauthorized},
		{"POST", "/admin/updates/stage", "csrf=valid-csrf", false, http.StatusUnauthorized},
		{"POST", "/admin/updates/stage", "csrf=bad-csrf", true, http.StatusForbidden},
		{"POST", "/admin/updates/install", "csrf=valid-csrf&action=apt-upgrade", false, http.StatusUnauthorized},
		{"POST", "/admin/updates/install", "csrf=bad-csrf&action=apt-upgrade", true, http.StatusForbidden},
		{"GET", "/admin/updates/stage", "", true, http.StatusOK},
	} {
		r := httptest.NewRequest(test.method, "https://localhost"+test.path, strings.NewReader(test.form))
		r.RemoteAddr = "127.0.0.1:12345"
		if test.method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if test.authed {
			r.AddCookie(&http.Cookie{Name: adminCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("%s %s: expected %d, got %d", test.method, test.path, test.status, w.Code)
		}
	}
}
