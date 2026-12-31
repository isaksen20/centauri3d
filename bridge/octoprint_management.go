package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"centauri3d/internal/usbpair"
)

type OctoAction struct {
	Action      string `json:"action"`
	Plugin      string `json:"plugin,omitempty"`
	AutoConnect *bool  `json:"auto_connect,omitempty"`
}

type OctoPlugin struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`
	Description  string `json:"description,omitempty"`
	Bundled      bool   `json:"bundled"`
	Enabled      bool   `json:"enabled"`
	CanToggle    bool   `json:"can_toggle"`
	CanUninstall bool   `json:"can_uninstall"`
	Pending      string `json:"pending,omitempty"`
}

type OctoJob struct {
	File     string `json:"file"`
	Outcome  string `json:"outcome"`
	Time     int64  `json:"time"`
	Duration int64  `json:"duration"`
}

type OctoManagement struct {
	Version     string       `json:"version"`
	Port        string       `json:"port,omitempty"`
	Baud        int          `json:"baud,omitempty"`
	State       string       `json:"state"`
	AutoConnect bool         `json:"auto_connect"`
	SafeMode    bool         `json:"safe_mode"`
	CanChange   bool         `json:"can_change"`
	CanInstall  bool         `json:"can_install"`
	CanRestart  bool         `json:"can_restart"`
	Plugins     []OctoPlugin `json:"plugins"`
	Catalog     []OctoPlugin `json:"catalog"`
	Jobs        []OctoJob    `json:"jobs,omitempty"`
	Notice      string       `json:"notice,omitempty"`
}

var octoNodeHTTP = client(45 * time.Second)

func (h *Hub) NodeOctoManagement(ctx context.Context, id string, action *OctoAction) (OctoManagement, error) {
	p, err := h.get(id)
	if err != nil || p.Kind != "marlin" || p.Address == usbLocalAddress || !usbpair.ValidToken(p.Key) {
		return OctoManagement{}, errors.New("Velg en paret OctoPrint USB-node")
	}
	u, err := p.endpoint()
	if err != nil {
		return OctoManagement{}, err
	}
	transport, err := p.pinnedUSBTransport()
	if err != nil {
		return OctoManagement{}, err
	}
	method := http.MethodGet
	var body io.Reader
	if action != nil {
		method = http.MethodPost
		data, _ := json.Marshal(action)
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(u.String(), "/")+"/node/maintenance/octoprint", body)
	if err != nil {
		return OctoManagement{}, err
	}
	request.Header.Set("Authorization", "Bearer "+p.Key)
	request.Header.Set("Content-Type", "application/json")
	client := *octoNodeHTTP
	client.Transport = transport
	response, err := client.Do(request)
	if err != nil {
		return OctoManagement{}, errors.New("Fikk ikke kontakt med OctoPrint-noden")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return OctoManagement{}, errors.New("Oppdater noden og aktiver vedlikeholdstilgang under Nodetilganger")
	}
	if response.StatusCode != http.StatusOK {
		var failure struct{ Error string }
		if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&failure) == nil && failure.Error != "" {
			return OctoManagement{}, errors.New(failure.Error)
		}
		return OctoManagement{}, errors.New("Noden avviste OctoPrint-handlingen")
	}
	var data OctoManagement
	err = json.NewDecoder(io.LimitReader(response.Body, 256<<10)).Decode(&data)
	return data, err
}
