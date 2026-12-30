package usbvideo

import (
	"encoding/json"
	"io"
	"net/http"
)

const Address = "127.0.0.1:8088"

func Endpoint(action string) string {
	switch action {
	case "state", "snapshot", "stream":
		return "/" + action
	}
	return ""
}

// Online reports whether µStreamer has frames from the actual capture device.
func Online(response *http.Response) bool {
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var state struct {
		Result struct {
			Source struct {
				Online bool
			}
		}
	}
	return json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&state) == nil && state.Result.Source.Online
}
