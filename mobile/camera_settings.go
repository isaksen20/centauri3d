package mobile

import (
	"bytes"
	"encoding/json"
	"net/url"
)

func (r *Remote) CameraSettings(id string) (string, error) {
	data, err := r.request("GET", "/v1/camera-settings?id="+url.QueryEscape(id), "", nil, 0)
	return string(data), err
}

func (r *Remote) SaveCameraSettings(id, values, password string, reset bool) (string, error) {
	payload := struct {
		Values   json.RawMessage `json:"values,omitempty"`
		Password string          `json:"password"`
		Reset    bool            `json:"reset,omitempty"`
	}{Password: password, Reset: reset}
	if !reset {
		payload.Values = json.RawMessage(values)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	data, err := r.request("PUT", "/v1/camera-settings?id="+url.QueryEscape(id), "application/json", bytes.NewReader(body), int64(len(body)))
	return string(data), err
}
