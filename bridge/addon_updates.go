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

type AddonUpdate struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Available string `json:"available,omitempty"`
	Phase     string `json:"phase,omitempty"`
	Message   string `json:"message,omitempty"`
	CanUpdate bool   `json:"can_update"`
	Node      string `json:"node,omitempty"`
	Host      string `json:"host,omitempty"`
}

func (h *Hub) NodeAddonUpdates(ctx context.Context, id, addon string) ([]AddonUpdate, error) {
	p, err := h.get(id)
	if err != nil || p.Kind != "marlin" || !usbpair.ValidToken(p.Key) {
		return nil, errors.New("Noden må være paret for å oppdatere tillegg")
	}
	method := http.MethodGet
	endpoint := "/maintenance/addons"
	if addon != "" {
		method = http.MethodPost
		endpoint += "?" + url.Values{"addon": {addon}}.Encode()
	}
	res, err := p.requestContext(ctx, lanHTTP, method, endpoint, "", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var result []AddonUpdate
	err = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&result)
	return result, err
}
