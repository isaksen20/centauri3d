package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"

	"centauri3d/bridge"
	"centauri3d/mobile"
)

func TestPairingRequiresPinAndRevokesToken(t *testing.T) {
	dir := t.TempDir()
	hub, err := bridge.NewHub("")
	if err != nil {
		t.Fatal(err)
	}
	salt := random(16)
	a := &app{
		hub: hub, directory: dir, credentials: credentials{User: "printer-owner", Salt: salt, Hash: passwordHash("pairing-password", salt)},
		sessions: make(map[string]session), limit: make(map[string]quota), pairSlots: make(chan struct{}, 2),
	}
	s := httptest.NewUnstartedServer(a.routes())
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	s.StartTLS()
	defer s.Close()
	hash := sha256.Sum256(s.Certificate().Raw)
	pin := hex.EncodeToString(hash[:])
	wrong, err := mobile.Connect(s.URL, strings.Repeat("0", 64), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wrong.Pair("printer-owner", "pairing-password"); err == nil {
		t.Fatal("wrong pin was accepted")
	}
	client, err := mobile.Connect(s.URL, pin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Call("printers", "", ""); err == nil {
		t.Fatal("unauthenticated API was accepted")
	}
	if _, err = client.Pair("printer-owner", "wrong"); err == nil {
		t.Fatal("wrong password was accepted")
	}
	token, err := client.Pair("printer-owner", "pairing-password")
	if err != nil || token == "" {
		t.Fatalf("pairing failed: %v", err)
	}
	if _, err = client.Call("printers", "", ""); err != nil {
		t.Fatal(err)
	}
	var stored map[string]session
	if err = readJSONFile(dir+"/sessions.json", &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored[digest(token)]; !ok {
		t.Fatal("token hash was not persisted")
	}
	if _, ok := stored[token]; ok {
		t.Fatal("plain token was persisted")
	}
	if err = client.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Call("printers", "", ""); err == nil {
		t.Fatal("revoked token was accepted")
	}
}
