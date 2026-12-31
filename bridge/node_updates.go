package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"centauri3d/internal/updates"
	"centauri3d/internal/usbpair"
)

type NodeUpdateStatus struct {
	Installed     string                    `json:"installed"`
	Update        string                    `json:"update"`
	Problem       string                    `json:"problem,omitempty"`
	Stage         updates.StageStatus       `json:"stage"`
	Install       updates.InstallStatus     `json:"install"`
	CanInstall    bool                      `json:"can_install"`
	Reboot        bool                      `json:"reboot"`
	Shutdown      bool                      `json:"shutdown"`
	AllowShutdown bool                      `json:"allow_shutdown"`
	CanStart      bool                      `json:"can_start"`
	Auto          updates.AutoInstallStatus `json:"auto"`
}

var nodeMaintenanceHTTP = client(25 * time.Second)

func (h *Hub) NodeMaintenance(ctx context.Context, id, operation, target string) (NodeUpdateStatus, error) {
	p, err := h.get(id)
	if err != nil {
		return NodeUpdateStatus{}, err
	}
	if p.Kind != "marlin" || p.Address == usbLocalAddress || !usbpair.ValidToken(p.Key) {
		return NodeUpdateStatus{}, errors.New("Noden må være paret med hovedserveren for å kunne vedlikeholdes.")
	}
	method, endpoint := http.MethodGet, "/maintenance/update"
	switch operation {
	case "status":
	case "stage":
		method = http.MethodPost
	case "reboot", "shutdown", "start", "install", "activate":
		method, endpoint = http.MethodPost, "/maintenance/"+operation
	default:
		return NodeUpdateStatus{}, errors.New("Ukjent vedlikeholdshandling")
	}
	u, err := p.endpoint()
	if err != nil {
		return NodeUpdateStatus{}, err
	}
	transport, err := p.pinnedUSBTransport()
	if err != nil {
		return NodeUpdateStatus{}, err
	}
	c := *nodeMaintenanceHTTP
	c.Transport = transport
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(u.String(), "/")+"/node"+endpoint, nil)
	if err != nil {
		return NodeUpdateStatus{}, err
	}
	request.Header.Set("Authorization", "Bearer "+p.Key)
	if operation == "start" || operation == "install" || operation == "activate" {
		query := request.URL.Query()
		query.Set("version", target)
		request.URL.RawQuery = query.Encode()
	}
	response, err := c.Do(request)
	if err != nil {
		return NodeUpdateStatus{}, errors.New("Fikk ikke kontakt med noden")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return NodeUpdateStatus{}, errors.New("Oppgrader noden og gi hovedserveren vedlikeholdstilgang under Serverrolle.")
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		var result struct{ Error string }
		if json.NewDecoder(io.LimitReader(response.Body, 2048)).Decode(&result) == nil && result.Error != "" {
			return NodeUpdateStatus{}, errors.New(result.Error)
		}
		return NodeUpdateStatus{}, errors.New("Noden avviste vedlikeholdshandlingen")
	}
	if operation == "reboot" || operation == "shutdown" {
		return NodeUpdateStatus{}, nil
	}
	var status NodeUpdateStatus
	if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&status) != nil || status.Installed == "" {
		return NodeUpdateStatus{}, errors.New("Noden returnerte ugyldig oppdateringsstatus")
	}
	return status, nil
}
