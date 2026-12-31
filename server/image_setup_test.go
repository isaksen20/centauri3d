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
	config, err = readImageConfig(strings.NewReader("USERNAME=admin\nPASSWORD=lokalt passord\nAPI_PORT=8653\nHTTPS_ADDRESS=https://verksted.local:8554/\n"))
	if err != nil || config.apiPort != "8653" || config.httpsAddress != "verksted.local" {
		t.Fatalf("unexpected custom network configuration: %q %q, %v", config.apiPort, config.httpsAddress, err)
	}
	if config, err := readImageConfig(strings.NewReader("API_PORT=8553\nHTTPS_ADDRESS=\n")); err != nil || config.user != "" {
		t.Fatal("blank template should still be ignored")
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
		credentials + "API_PORT=8554",
		credentials + "API_PORT=65536",
		credentials + "HTTPS_ADDRESS=http://centauri.local",
		credentials + "HTTPS_ADDRESS=https://centauri.local:8653",
		credentials + "HTTPS_ADDRESS=https://centauri.local/admin",
		credentials + "HTTPS_ADDRESS=https://someone@centauri.local",
		credentials + "HTTPS_ADDRESS=https://centauri.example",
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
	if err := importImageCredentials(dir, "admin", strings.NewReader(password), "8653", "verksted.local"); err != nil {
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
	var settings adminSettings
	if err := readJSONFile(filepath.Join(dir, "server-settings.json"), &settings); err != nil ||
		settings.APIPort != "8653" || settings.PanelHost != "verksted.local" || !settings.Discovery {
		t.Fatalf("initial server network settings: %+v, %v", settings, err)
	}
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(initial, []byte(password)) {
		t.Fatal("plaintext password in credentials")
	}
	if err := importImageCredentials(dir, "other", strings.NewReader("replacement-password"), "", ""); err == nil {
		t.Fatal("overwrote existing administrator")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(initial, after) {
		t.Fatal("existing administrator record changed")
	}
}
