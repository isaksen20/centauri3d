package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	"centauri3d/internal/usbpair"
)

type OctoSlicerAccess struct {
	Enabled     bool   `json:"enabled"`
	Key         string `json:"key,omitempty"`
	Certificate string `json:"certificate,omitempty"`
}

func (h *Hub) NodeOctoSlicer(ctx context.Context, id, action string) (OctoSlicerAccess, error) {
	var result OctoSlicerAccess
	p, err := h.get(id)
	if err != nil {
		return result, err
	}
	if p.Kind != "marlin" || p.Address == usbLocalAddress || !usbpair.ValidToken(p.Key) {
		return result, errors.New("Noden må være paret for å administrere slicertilgang")
	}
	method, endpoint := http.MethodGet, "/maintenance/octoprint-slicer"
	if action != "" {
		method = http.MethodPut
		endpoint += "?" + url.Values{"action": {action}}.Encode()
	}
	response, err := p.requestContext(ctx, lanHTTP, method, endpoint, "", nil)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	err = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&result)
	return result, err
}
