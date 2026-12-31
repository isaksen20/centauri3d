package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"centauri3d/internal/usbpair"
)

type PrinterPowerRequest struct {
	Address string `json:"address"`
	Webhook string `json:"webhook"`
	On      bool   `json:"on"`
}

func (h *Hub) NodePrinterPower(ctx context.Context, id string, action PrinterPowerRequest) error {
	p, err := h.get(id)
	if err != nil || p.Kind != "marlin" || !usbpair.ValidToken(p.Key) {
		return errors.New("Velg en paret USB-node")
	}
	address, err := p.endpoint()
	if err != nil {
		return err
	}
	transport, err := p.pinnedUSBTransport()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(action)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(address.String(), "/")+"/node/maintenance/printer-power", bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+p.Key)
	request.Header.Set("Content-Type", "application/json")
	httpClient := *octoNodeHTTP
	httpClient.Transport = transport
	response, err := httpClient.Do(request)
	if err != nil {
		return errors.New("Fikk ikke kontakt med USB-noden")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return errors.New("Oppdater noden og gi hovedserveren vedlikeholdstilgang")
	}
	if response.StatusCode == http.StatusOK {
		return nil
	}
	var result struct{ Error string }
	if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result) == nil && result.Error != "" {
		return errors.New(result.Error)
	}
	return errors.New("Noden avviste strømhandlingen")
}
