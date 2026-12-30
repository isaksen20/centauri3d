package main

import (
	"bytes"
	"crypto/subtle"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageConfigReadsBOMAndKeepsSpecialCharacters(t *testing.T) {
	config, err := readImageConfig(strings.NewReader(
		"\uFEFF# Test\r\nWIFI_SSID=Test # = Wi-Fi Æ\r\nWIFI_PASSWORD=p\\\"a#ss=ord\r\nWIFI_COUNTRY=NO\r\n" +
			"USERNAME=Testbruker\r\nPASSWORD=mitt_=#_passord\r\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	if config.ssid != "Test # = Wi-Fi Æ" || config.wifiPassword != "p\\\"a#ss=ord" ||
		config.password != "mitt_=#_passord" || config.user != "Testbruker" {
		t.Fatal("the parser changed text values")
	}
	config, err = readImageConfig(strings.NewReader("USERNAME=admin\nPASSWORD=lokalt passord\n"))
	if err != nil || config.user != "admin" || config.ssid != "" {
		t.Fatalf("Ethernet setup without Wi-Fi returned %+v, %v", config, err)
	}
}

func TestImageConfigRejectsInvalidValues(t *testing.T) {
	const credentials = "USERNAME=admin\nPASSWORD=mitt-passtegn\n"
	for _, input := range []string{
		"USERNAME=admin\nPASSWORD=kort",
		credentials + "USERNAME=other",
		credentials + "WIFI_COUNTRY=ZZ",
		credentials + "WIFI_SSID=Test\nWIFI_PASSWORD=short\nWIFI_COUNTRY=NO",
		credentials + "WIFI_PASSWORD=passord1\nWIFI_COUNTRY=NO",
		credentials + "WIFI_SSID=Test\nWIFI_PASSWORD=passord1",
		credentials + "UNSUPPORTED=verdi",
		credentials + "WIFI_SSID=\x00",
		strings.Repeat("x", 8193),
	} {
		if _, err := readImageConfig(strings.NewReader(input)); err == nil {
			t.Fatal("accepted invalid setup file")
		}
	}
}

func TestImageCredentialsOnlyReplacePendingSetup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	pending := newCredentials("", "initial-setup-password")
	pending.Setup = true
	if err := writeJSONFile(path, pending); err != nil {
		t.Fatal(err)
	}
	const password = "mitt_=#_passord"
	if err := importImageCredentials(dir, "admin", strings.NewReader(password)); err != nil {
		t.Fatal(err)
	}
	var current credentials
	if err := readJSONFile(path, &current); err != nil {
		t.Fatal(err)
	}
	if current.Setup || !current.ControlSetup || current.User != "admin" ||
		subtle.ConstantTimeCompare(current.Hash, passwordHash(password, current.Salt)) != 1 {
		t.Fatal("Centauri3D credentials were not created correctly")
	}
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(initial, []byte(password)) {
		t.Fatal("plaintext password in credentials")
	}
	if err := importImageCredentials(dir, "other", strings.NewReader("replacement-password")); err == nil {
		t.Fatal("overwrote existing administrator")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(initial, after) {
		t.Fatal("existing administrator record changed")
	}
}
