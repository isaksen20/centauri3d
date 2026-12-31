package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"centauri3d/internal/usbpair"
)

func (h *Hub) IsUSB(id string) bool {
	p, err := h.get(id)
	return err == nil && p.Kind == "marlin" && (p.Address == usbLocalAddress || usbpair.ValidToken(p.Key))
}

func (h *Hub) IsLocalUSB(id string) bool {
	p, err := h.get(id)
	return err == nil && p.Kind == "marlin" && p.Address == usbLocalAddress
}

func (h *Hub) NodeReconnect(ctx context.Context, id string, start bool) (Object, error) {
	method := http.MethodGet
	if start {
		method = http.MethodPost
	}
	return h.nodeSerialRequest(ctx, id, method, "/serial/reconnect")
}

func (h *Hub) NodeDisconnect(ctx context.Context, id string) (Object, error) {
	return h.nodeSerialRequest(ctx, id, http.MethodPost, "/serial/disconnect")
}

func (h *Hub) nodeSerialRequest(ctx context.Context, id, method, path string) (Object, error) {
	p, err := h.get(id)
	if err != nil || p.Kind != "marlin" || !usbpair.ValidToken(p.Key) {
		return nil, errors.New("USB-noden må være paret med hovedserveren")
	}
	response, err := p.requestContext(ctx, lanHTTP, method, path, "", nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var result Object
	err = json.NewDecoder(io.LimitReader(response.Body, 2048)).Decode(&result)
	return result, err
}
