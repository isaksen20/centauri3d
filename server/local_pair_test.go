package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
)

func TestInvitationExpiresAndIsConsumedOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	if err := initServer(dir, "printer-owner"); err != nil {
		t.Fatal(err)
	}
	invite, err := newInvitation(dir, "192.168.1.20:8553")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := lanpair.Parse(invite.String())
	if err != nil || decoded != invite {
		t.Fatalf("invalid generated invitation: %v", err)
	}
	now := time.Now()
	if err := consumeInvitation(dir, invite.Secret, now.Add(invitationTTL)); err == nil {
		t.Fatal("expired invitation redeemed")
	}
	var redeemed atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if consumeInvitation(dir, invite.Secret, now) == nil {
				redeemed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := redeemed.Load(); n != 1 {
		t.Fatalf("%d successful redemptions", n)
	}
}

func TestInternetPeerCannotRedeemLocalInvitation(t *testing.T) {
	dir := t.TempDir()
	if err := initServer(dir, "test"); err != nil {
		t.Fatal(err)
	}
	invitation, err := newInvitation(dir, "192.168.1.20:8553")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{hub: &bridge.Hub{}, directory: dir}
	r := httptest.NewRequest("POST", "/v1/pair/local", strings.NewReader(`{"secret":"`+invitation.Secret+`"}`))
	r.RemoteAddr = "198.51.100.12:40000"
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unexpected status %d", w.Code)
	}
	if err := consumeInvitation(filepath.Clean(dir), invitation.Secret, time.Now()); err != nil {
		t.Fatal("a request from outside the LAN consumed the invitation")
	}
}

func TestRemoteInvitationRequiresRemoteScopeAndWorksOnce(t *testing.T) {
	dir := t.TempDir()
	if err := initServer(dir, "test"); err != nil {
		t.Fatal(err)
	}
	local, err := newInvitation(dir, "192.168.1.20:8553")
	if err != nil {
		t.Fatal(err)
	}
	remote, err := storeInvitation(dir, "192.0.2.20:8553", true)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := lanpair.Parse(remote.String())
	if err != nil || decoded != remote {
		t.Fatalf("invalid remote QR payload: %v", err)
	}
	if consumeInvitation(dir, remote.Secret, time.Now()) == nil {
		t.Fatal("local pairing redeemed a remote code")
	}
	a := &app{directory: dir, limit: make(map[string]quota), sessions: make(map[string]session)}
	handler := a.routes()
	pair := func(secret string) int {
		r := httptest.NewRequest(http.MethodPost, "https://192.0.2.20:8553/v1/pair/remote", strings.NewReader(`{"secret":"`+secret+`"}`))
		r.RemoteAddr = "198.51.100.12:40000"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if pair(local.Secret) != http.StatusUnauthorized || pair(remote.Secret) != http.StatusOK || pair(remote.Secret) != http.StatusUnauthorized {
		t.Fatal("remote endpoint did not enforce scope and single use")
	}
}
