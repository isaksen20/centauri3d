package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTerminalGrantRequiresSessionAndSameOrigin(t *testing.T) {
	const secret = "1234567890123456789012345678901234567890123"
	const other = "9876543210987654321098765432109876543210987"
	key := digest(secret)
	a := &app{browserSessions: map[string]browserSession{
		key: {Expires: time.Now().Add(time.Hour)}, digest(other): {Expires: time.Now().Add(time.Hour)},
	}}
	called := 0
	a.terminal = &terminalState{optedIn: func() bool { return true }, proxy: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusNoContent)
	})}
	if err := a.terminal.grant(context.Background(), key, func() {}); err != nil {
		t.Fatal(err)
	}
	defer a.terminal.stop(key)
	grant := a.terminal.get(key)
	for _, test := range []struct {
		session, origin, upgrade string
		code                     int
	}{
		{secret, "https://local.example", "websocket", http.StatusNoContent},
		{secret, "", "websocket", http.StatusForbidden},
		{secret, "https://other.example", "websocket", http.StatusForbidden},
		{other, "https://local.example", "", http.StatusUnauthorized},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://local.example/admin/linux/cockpit/socket", nil)
		req.AddCookie(&http.Cookie{Name: adminCookie, Value: test.session})
		req.Header.Set("Origin", test.origin)
		req.Header.Set("Upgrade", test.upgrade)
		res := httptest.NewRecorder()
		a.terminalProxy(res, req)
		if res.Code != test.code {
			t.Fatalf("got HTTP %d, want HTTP %d", res.Code, test.code)
		}
	}
	a.terminal.stop(key)
	if called != 1 || grant.Err() == nil || a.terminal.get(key) != nil {
		t.Fatal("the terminal session did not terminate")
	}
}

func TestTerminalDisableRevokesGrantAndReleasesMaintenance(t *testing.T) {
	a := &app{directory: t.TempDir(), terminal: &terminalState{optedIn: func() bool { return true }}}
	if !a.maintenance.arm() {
		t.Fatal("unable to reserve maintenance")
	}
	if err := a.terminal.grant(context.Background(), "admin", a.maintenance.disarm); err != nil {
		t.Fatal(err)
	}
	if a.maintenance.enter() {
		t.Fatal("printer work began during terminal maintenance")
	}
	session := a.terminal.get("admin")
	if err := a.setTerminalDisabled(true); err != nil {
		t.Fatal(err)
	}
	if !a.terminalDisabled() || session.Err() == nil || !a.maintenance.enter() {
		t.Fatal("disabling the terminal did not revoke the session and release maintenance")
	}
	a.maintenance.leave()
}
