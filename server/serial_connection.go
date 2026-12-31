package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"centauri3d/bridge"
)

const octoConnectionURL = "http://127.0.0.1:5000/api/connection"

var errOctoUSBAccess = errors.New("OctoPrint avviste nodens API-nøkkel eller mangler tilgang til USB-tilkoblingen")

var usbSerialHTTP = &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type serialAttempt struct {
	Active bool   `json:"active"`
	Error  string `json:"error,omitempty"`
}

type serialRecord struct {
	Port string
	Baud int
}

type serialConnection struct {
	Current struct {
		State, Port string
		Baudrate    int
	}
	Options struct {
		Ports          []string
		Baudrates      []int
		PortPreference string
		Autoconnect    bool
	}
}

type serialState struct {
	mu      sync.Mutex
	last    serialRecord
	attempt serialAttempt
}

func octoSerial(ctx context.Context, client *http.Client, url, key, port string, baud int) (serialConnection, error) {
	var result serialConnection
	method := http.MethodGet
	var body io.Reader
	if port != "" {
		method = http.MethodPost
		body = strings.NewReader(fmt.Sprintf(`{"command":"connect","port":%s,"baudrate":%d}`, strconv.Quote(port), baud))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return result, err
	}
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return result, errors.New("Fikk ikke kontakt med OctoPrint på noden")
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return result, errOctoUSBAccess
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return result, fmt.Errorf("OctoPrint svarte HTTP %d på USB-tilkoblingen", res.StatusCode)
	}
	if method == http.MethodGet {
		err = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&result)
	}
	return result, err
}

func (c serialConnection) connected() bool {
	if !isUSBPort(c.Current.Port) {
		return false
	}
	switch strings.ToLower(c.Current.State) {
	case "operational", "ready", "printing", "paused", "pausing", "resuming", "starting", "cancelling", "finishing":
		return true
	}
	return false
}

func (c serialConnection) disconnected() bool {
	switch strings.ToLower(c.Current.State) {
	case "offline", "closed", "offline after error", "error":
		return true
	}
	return false
}

func (c serialConnection) port(last serialRecord) (string, error) {
	// OctoPrint's explicit preference also lets the operator deliberately
	// change the USB device after replacing or moving a printer.
	for _, candidate := range []string{c.Options.PortPreference, last.Port} {
		if !isUSBPort(candidate) {
			continue
		}
		if !slices.Contains(c.Options.Ports, candidate) {
			return "", errors.New("Den valgte USB-porten er ikke tilgjengelig på noden")
		}
		return candidate, nil
	}
	var ports []string
	for _, port := range c.Options.Ports {
		if isUSBPort(port) {
			ports = append(ports, port)
		}
	}
	switch len(ports) {
	case 0:
		return "", errors.New("Fant ingen USB-skriver på noden")
	case 1:
		return ports[0], nil
	default:
		return "", errors.New("Velg USB-port i OctoPrint fordi noden har flere USB-tilkoblinger")
	}
}

func (a *app) rememberSerial(c serialConnection) {
	if !c.connected() || c.Current.Baudrate <= 0 {
		return
	}
	a.serial.mu.Lock()
	defer a.serial.mu.Unlock()
	last := serialRecord{c.Current.Port, c.Current.Baudrate}
	if a.serial.last == last {
		return
	}
	a.serial.last = last
	if err := writeJSONFile(filepath.Join(a.directory, "serial-connection.json"), last); err != nil {
		log.Printf("Kunne ikke lagre USB-hastighet: %v", err)
	}
}

func reconnectSerial(ctx context.Context, read func() (serialConnection, error), connect func(string, int) error, last serialRecord, wait time.Duration) (serialConnection, error) {
	initial, err := read()
	if err != nil || initial.connected() {
		return initial, err
	}
	if !initial.disconnected() {
		return initial, errors.New("OctoPrint kobler til eller skriveren er opptatt")
	}
	port, err := initial.port(last)
	if err != nil {
		return initial, err
	}
	rates := []int{0}
	if port == last.Port && last.Baud > 0 && slices.Contains(initial.Options.Baudrates, last.Baud) {
		rates = []int{last.Baud, 0}
	}
	for _, rate := range rates {
		state, err := read()
		if err != nil || state.connected() {
			return state, err
		}
		if !state.disconnected() {
			return state, errors.New("OctoPrint kobler allerede til eller skriveren er opptatt")
		}
		currentPort, err := state.port(last)
		if err != nil {
			return state, err
		}
		if currentPort != port {
			return state, errors.New("USB-porten ble endret under tilkobling")
		}
		if err := connect(port, rate); err != nil {
			return state, err
		}
		timeout := 20 * time.Second
		if rate == 0 {
			timeout = 75 * time.Second
		}
		deadline := time.Now().Add(timeout)
		for polls := 0; ; polls++ {
			select {
			case <-ctx.Done():
				return state, ctx.Err()
			case <-time.After(wait):
			}
			state, err = read()
			if err != nil || state.connected() {
				return state, err
			}
			// The connect request is asynchronous. Check twice before
			// treating a freshly reported Closed state as failure.
			if polls > 0 && state.disconnected() {
				break
			}
			if time.Now().After(deadline) {
				return state, errors.New("OctoPrint ble ikke ferdig med USB-tilkoblingen")
			}
		}
	}
	return initial, errors.New("Fant ingen baudrate som kunne koble til skriveren")
}

func (a *app) serialEndpoint(w http.ResponseWriter, r *http.Request, local bool) {
	config := a.usbConfig()
	if local || a.hub.IsLocalUSB(r.URL.Query().Get("id")) {
		if config.Role != "node" || config.Key == "" {
			fail(w, http.StatusConflict, "USB-noden mangler OctoPrint-oppsett")
			return
		}
		a.serial.mu.Lock()
		defer a.serial.mu.Unlock()
		if r.Method == http.MethodPost && !a.serial.attempt.Active {
			if !a.maintenanceRequest(w) {
				return
			}
			a.serial.attempt = serialAttempt{Active: true}
			go a.runSerialReconnect(config.Key, a.serial.last)
		}
		jsonReply(w, http.StatusOK, a.serial.attempt)
		return
	}
	status, err := a.hub.NodeReconnect(r.Context(), r.URL.Query().Get("id"), r.Method == http.MethodPost)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, status)
}

func (a *app) runSerialReconnect(key string, last serialRecord) {
	defer a.maintenance.leave()
	ctx, cancel := context.WithTimeout(a.serverContext, 110*time.Second)
	defer cancel()
	read := func() (serialConnection, error) { return octoSerial(ctx, usbSerialHTTP, octoConnectionURL, key, "", 0) }
	connect := func(port string, baud int) error {
		if cfg := a.usbConfig(); cfg.Role != "node" || cfg.Key != key {
			return errors.New("USB-nodens oppsett ble endret")
		}
		_, err := octoSerial(ctx, usbSerialHTTP, octoConnectionURL, key, port, baud)
		return err
	}
	connected, err := reconnectSerial(ctx, read, connect, last, time.Second)
	if err == nil {
		a.rememberSerial(connected)
	}
	a.serial.mu.Lock()
	defer a.serial.mu.Unlock()
	a.serial.attempt = serialAttempt{}
	if err != nil {
		a.serial.attempt.Error = err.Error()
	}
}

func (a *app) updateSerialStatus(id string, result any) {
	status, ok := result.(bridge.Object)
	if !ok || !a.hub.IsUSB(id) {
		return
	}
	status["usb_reconnect"] = true
	status["octoprint_management"] = true
	status["printer_power"] = a.configuredPrinterPower(id).Address != ""
	var connection bridge.Object
	if a.hub.IsLocalUSB(id) {
		a.serial.mu.Lock()
		connection = bridge.Object{"active": a.serial.attempt.Active, "error": a.serial.attempt.Error}
		a.serial.mu.Unlock()
	} else if status["state"] == "offline" || status["state"] == "busy" || status["state"] == "error" {
		ctx, cancel := context.WithTimeout(a.serverContext, 2*time.Second)
		defer cancel()
		connection, _ = a.hub.NodeReconnect(ctx, id, false)
	}
	if connection != nil {
		status["usb_connection"] = connection
	}
}

func (a *app) disconnectSerial(w http.ResponseWriter, r *http.Request, local bool) {
	id := r.URL.Query().Get("id")
	if !local && !a.hub.IsLocalUSB(id) {
		reply, err := a.hub.NodeDisconnect(r.Context(), id)
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		jsonReply(w, http.StatusOK, reply)
		return
	}
	config := a.usbConfig()
	if config.Role != "node" || config.Key == "" {
		fail(w, http.StatusConflict, "USB-noden mangler OctoPrint-oppsett")
		return
	}
	if !a.maintenance.arm() {
		fail(w, http.StatusConflict, "Vent til pågående skriverhandlinger er ferdige")
		return
	}
	defer a.maintenance.disarm()
	if installState(updateAgentState).BlocksWork() || !a.printersIdle(r.Context(), true) {
		fail(w, http.StatusConflict, "Bare en ledig USB-skriver kan kobles fra")
		return
	}
	connection, err := octoSerial(r.Context(), usbSerialHTTP, octoConnectionURL, config.Key, "", 0)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if !connection.disconnected() {
		state := strings.ToLower(connection.Current.State)
		if !connection.connected() || (state != "operational" && state != "ready") {
			fail(w, http.StatusConflict, "Bare en ledig USB-skriver kan kobles fra")
			return
		}
		octo := octoManager{key: config.Key}
		if err := octo.post(r.Context(), "/api/connection", bridge.Object{"command": "disconnect"}, nil); err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	jsonReply(w, http.StatusOK, bridge.Object{})
}
