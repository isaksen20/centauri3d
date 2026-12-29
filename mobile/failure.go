package mobile

import (
	"net/url"
	"strings"
)

func (r *Remote) FailureSettings(id string) (string, error) {
	data, err := r.request("GET", "/v1/failure-settings?id="+url.QueryEscape(id), "", nil, 0)
	return string(data), err
}

func (r *Remote) SaveFailureSettings(id, settings string) (string, error) {
	data, err := r.request("PUT", "/v1/failure-settings?id="+url.QueryEscape(id), "application/json", strings.NewReader(settings), int64(len(settings)))
	return string(data), err
}
