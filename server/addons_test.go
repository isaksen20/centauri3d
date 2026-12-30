package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAddonsRequiresAdminAndListsSupportedTools(t *testing.T) {
	const cookie = "1234567890123456789012345678901234567890123"
	a := &app{browserSessions: map[string]browserSession{digest(cookie): {Expires: time.Now().Add(time.Hour)}}}
	req := httptest.NewRequest(http.MethodGet, "https://localhost/admin/addons", nil)
	res := httptest.NewRecorder()
	a.adminAddons(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatalf("public add-on page returned %d", res.Code)
	}
	req.AddCookie(&http.Cookie{Name: adminCookie, Value: cookie})
	res = httptest.NewRecorder()
	a.adminAddons(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("logged-in add-on page returned %d", res.Code)
	}
	for _, name := range []string{"PrintSheriff", "OrcaSlicer", "Bubblewrap"} {
		if !strings.Contains(res.Body.String(), name) {
			t.Errorf("%s missing from the add-ons page", name)
		}
	}
}
