package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
)

type printerPowerConfig struct {
	Address string
	On      string
	Off     string
}

var haWebhookID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

var haWebhookHTTP = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func homeAssistantAddress(value string) (*url.URL, error) {
	value = strings.TrimSpace(value)
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	address, err := url.Parse(value)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") ||
		!lanpair.Private(net.ParseIP(address.Hostname())) || address.User != nil ||
		address.RawQuery != "" || address.ForceQuery || address.Fragment != "" ||
		(address.Path != "" && address.Path != "/") || address.RawPath != "" {
		return nil, errors.New("Bruk Home Assistants private IPv4-adresse og port, for eksempel 192.168.1.20:8123")
	}
	if address.Port() == "" && address.Scheme == "http" {
		address.Host = net.JoinHostPort(address.Hostname(), "8123")
	}
	address.Path = ""
	return address, nil
}

func (a *app) configuredPrinterPower(id string) printerPowerConfig {
	a.Lock()
	defer a.Unlock()
	return a.printerPower[id]
}

func (a *app) editPrinterPower(id, addressValue, on, off string, remove bool) error {
	if !a.hub.IsUSB(id) {
		return errors.New("Velg en registrert USB-skriver")
	}
	a.Lock()
	defer a.Unlock()
	next := make(map[string]printerPowerConfig, len(a.printerPower)+1)
	for key, value := range a.printerPower {
		next[key] = value
	}
	if remove {
		delete(next, id)
	} else {
		address, err := homeAssistantAddress(addressValue)
		if err != nil {
			return err
		}
		config := next[id]
		if on = strings.TrimSpace(on); on != "" {
			config.On = on
		}
		if off = strings.TrimSpace(off); off != "" {
			config.Off = off
		}
		if !haWebhookID.MatchString(config.On) || !haWebhookID.MatchString(config.Off) || config.On == config.Off {
			return errors.New("Oppgi to forskjellige webhook-ID-er på minst 16 tegn")
		}
		config.Address = address.String()
		next[id] = config
	}
	if err := writeJSONFile(filepath.Join(a.directory, "printer-power.json"), next); err != nil {
		return err
	}
	a.printerPower = next
	return nil
}

func sendPrinterWebhook(ctx context.Context, client *http.Client, action bridge.PrinterPowerRequest) error {
	address, err := homeAssistantAddress(action.Address)
	if err != nil {
		return err
	}
	if !haWebhookID.MatchString(action.Webhook) {
		return errors.New("Ugyldig Home Assistant-webhook")
	}
	address.Path = "/api/webhook/" + action.Webhook
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address.String(), nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("Fikk ikke kontakt med Home Assistant fra noden")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("Home Assistant avviste webhooken. Sjekk oppsettet og at den tillater POST")
	}
	return nil
}

func (a *app) performPrinterPower(w http.ResponseWriter, r *http.Request, request bridge.PrinterPowerRequest) {
	if !a.maintenance.arm() {
		fail(w, http.StatusConflict, "Vent til pågående skriverhandlinger er ferdige")
		return
	}
	defer a.maintenance.disarm()
	usb := a.usbConfig()
	if usb.Role != "node" || usb.Key == "" {
		fail(w, http.StatusConflict, "USB-noden mangler OctoPrint-oppsett")
		return
	}
	if installState(updateAgentState).BlocksWork() || !a.printersIdle(r.Context(), request.On) {
		fail(w, http.StatusConflict, "USB-skriveren må være ledig før strømmen kan endres")
		return
	}
	if err := sendPrinterWebhook(r.Context(), haWebhookHTTP, request); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	// Keep the gate briefly, so a new print cannot start while HA changes the switch.
	if !request.On {
		time.Sleep(2 * time.Second)
	}
	jsonReply(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (a *app) nodePrinterPower(w http.ResponseWriter, r *http.Request) {
	var request bridge.PrinterPowerRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&request) != nil {
		fail(w, http.StatusBadRequest, "Ugyldig strømforespørsel")
		return
	}
	a.performPrinterPower(w, r, request)
}

func (a *app) printerPowerAPI(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	config := a.configuredPrinterPower(id)
	if config.Address == "" || !a.hub.IsUSB(id) {
		fail(w, http.StatusNotFound, "Sett opp Home Assistant under Skrivere på hovedserveren")
		return
	}
	var input struct{ On *bool }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || input.On == nil {
		fail(w, http.StatusBadRequest, "Velg slå på eller slå av")
		return
	}
	action := bridge.PrinterPowerRequest{Address: config.Address, Webhook: config.Off, On: *input.On}
	if action.On {
		action.Webhook = config.On
	}
	if a.hub.IsLocalUSB(id) {
		a.performPrinterPower(w, r, action)
		return
	}
	if err := a.hub.NodePrinterPower(r.Context(), id, action); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, map[string]string{"status": "sent"})
}
