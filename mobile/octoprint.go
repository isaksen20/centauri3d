package mobile

import (
	"net/url"
	"strings"
)

func (r *Remote) OctoPrint(id, action string) (string, error) {
	path := "/v1/octoprint?id=" + url.QueryEscape(id)
	if action == "" {
		response, err := r.request("GET", path, "", nil, 0)
		return string(response), err
	}
	response, err := r.request("POST", path, "application/json", strings.NewReader(action), int64(len(action)))
	return string(response), err
}

func (r *Remote) PrinterPower(id string, on bool) error {
	action := "{\"on\":false}"
	if on {
		action = "{\"on\":true}"
	}
	_, err := r.request("POST", "/v1/printer-power?id="+url.QueryEscape(id), "application/json", strings.NewReader(action), int64(len(action)))
	return err
}
