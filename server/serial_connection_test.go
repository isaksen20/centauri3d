package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"centauri3d/bridge"
)

func TestReconnectSerialUsesKnownRateThenAutomatic(t *testing.T) {
	var rates []int
	octo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "octo-key" {
			t.Error("missing OctoPrint credential")
		}
		connection := serialConnection{}
		connection.Current.State = "Closed"
		connection.Options.Ports = []string{"VIRTUAL", "/dev/ttyUSB0"}
		connection.Options.Baudrates = []int{115200, 250000}
		if r.Method == http.MethodPost {
			var command struct {
				Command, Port string
				Baudrate      int
			}
			if err := json.NewDecoder(r.Body).Decode(&command); err != nil || command.Command != "connect" || command.Port != "/dev/ttyUSB0" {
				t.Errorf("invalid reconnect request: %+v, %v", command, err)
			}
			rates = append(rates, command.Baudrate)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if len(rates) > 0 && rates[len(rates)-1] == 0 {
			connection.Current.State = "Operational"
			connection.Current.Port = "/dev/ttyUSB0"
			connection.Current.Baudrate = 250000
		}
		_ = json.NewEncoder(w).Encode(connection)
	}))
	defer octo.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	read := func() (serialConnection, error) {
		return octoSerial(ctx, octo.Client(), octo.URL, "octo-key", "", 0)
	}
	connect := func(port string, baud int) error {
		_, err := octoSerial(ctx, octo.Client(), octo.URL, "octo-key", port, baud)
		return err
	}
	result, err := reconnectSerial(ctx, read, connect, serialRecord{"/dev/ttyUSB0", 115200}, time.Millisecond)
	if err != nil || result.Current.Baudrate != 250000 || !reflect.DeepEqual(rates, []int{115200, 0}) {
		t.Fatalf("result = %+v, rates = %v, err = %v", result.Current, rates, err)
	}
	if _, err := reconnectSerial(ctx, read, connect, serialRecord{}, time.Millisecond); err != nil || len(rates) != 2 {
		t.Fatalf("already connected printer was touched: %v, %v", rates, err)
	}
	rates = nil
	if _, err := reconnectSerial(ctx, read, connect, serialRecord{}, time.Millisecond); err != nil || !reflect.DeepEqual(rates, []int{0}) {
		t.Fatalf("first connection did not use automatic baud: %v, %v", rates, err)
	}
}

func TestSerialReconnectKeepsAssignedPort(t *testing.T) {
	const assigned = "/dev/serial/by-id/usb-marlin"
	const other = "/dev/ttyUSB1"
	connection := serialConnection{}
	connection.Current.State = "Closed"
	connection.Options.Ports = []string{other}
	last := serialRecord{assigned, 115200}
	_, err := reconnectSerial(context.Background(), func() (serialConnection, error) {
		return connection, nil
	}, func(port string, rate int) error {
		t.Fatalf("attempted to open %s at %d baud instead of the assigned port", port, rate)
		return nil
	}, last, time.Millisecond)
	if err == nil {
		t.Fatal("missing assigned port should prevent reconnect")
	}

	connection.Options.Ports = append(connection.Options.Ports, assigned)
	if port, err := connection.port(last); err != nil || port != assigned {
		t.Fatalf("saved port = %q, err = %v", port, err)
	}
	connection.Options.PortPreference = other
	if port, err := connection.port(last); err != nil || port != other {
		t.Fatalf("explicit port = %q, err = %v", port, err)
	}
}

func TestNodeRecoversOctoPrintKeyWithoutChangingPairedPeers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "printers.json")
	if err := os.WriteFile(file, []byte(`[{"id":"local","name":"Stub","kind":"marlin","address":"http://127.0.0.1:5000","key":"current-octo-key"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	hub, err := bridge.NewHub(file)
	if err != nil {
		t.Fatal(err)
	}
	initial := usbRole{Role: "node", Key: "old-octo-key", Peers: map[string]usbPeer{"existing": {Label: "Main", Maintenance: true}}}
	a := &app{directory: dir, hub: hub, usbRole: initial}
	var attempted []string
	a.readNodeSerial(context.Background(), initial, func(_ context.Context, key string) (serialConnection, error) {
		attempted = append(attempted, key)
		if key == initial.Key {
			return serialConnection{}, errOctoUSBAccess
		}
		return serialConnection{}, nil
	})
	if !reflect.DeepEqual(attempted, []string{"old-octo-key", "current-octo-key"}) {
		t.Fatalf("unexpected credentials used in fixture: %v", attempted)
	}
	var saved usbRole
	if err := readJSONFile(filepath.Join(dir, "usb-node.json"), &saved); err != nil ||
		saved.Key != "current-octo-key" || !reflect.DeepEqual(initial.Peers, saved.Peers) {
		t.Fatalf("key or paired peers changed incorrectly: %v", err)
	}
	device, err := hub.Rename("local", "New printer name")
	if err != nil || device.ID != "local" || device.Name != "New printer name" || device.Key != "" {
		t.Fatalf("rename: device = %+v, error = %v", device, err)
	}
	reopened, err := bridge.NewHub(file)
	if err != nil || reopened.LocalUSBKey() != "current-octo-key" || reopened.List()[0].Name != device.Name {
		t.Fatalf("rename did not preserve the printer configuration: %v", err)
	}
}
