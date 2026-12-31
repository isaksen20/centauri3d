package mobile

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"centauri3d/bridge"
)

// Local holds the same printer adapters used by the Debian server.
type Local struct{ hub *bridge.Hub }

func Open(file string) (*Local, error) {
	hub, err := bridge.NewHub(file)
	if err != nil {
		return nil, err
	}
	return &Local{hub}, nil
}
func (l *Local) Call(op, id, input string) (string, error) {
	if op == "disconnect-serial" {
		v, err := l.hub.NodeDisconnect(context.Background(), id)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(v)
		return string(data), err
	}
	if op == "connect-serial" {
		v, err := l.hub.NodeReconnect(context.Background(), id, true)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(v)
		return string(data), err
	}
	v, err := l.hub.Call(op, id, []byte(input))
	if err != nil {
		return "", err
	}
	if status, ok := v.(bridge.Object); op == "status" && ok && l.hub.IsUSB(id) {
		status["usb_reconnect"] = true
		if status["state"] == "offline" || status["state"] == "busy" || status["state"] == "error" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if connection, err := l.hub.NodeReconnect(ctx, id, false); err == nil {
				status["usb_connection"] = connection
			}
		}
	}
	data, err := json.Marshal(v)
	return string(data), err
}
func (l *Local) Photo(id string) ([]byte, error) { return l.hub.Photo(id) }
func (l *Local) DownloadTimelapse(id, name, file string) error {
	video, err := l.hub.Timelapse(context.Background(), id, name)
	if err != nil {
		return err
	}
	return saveTimelapse(file, video)
}
func (l *Local) Upload(id, name, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = l.hub.Upload(id, name, f)
	return err
}

// Discover uses interface addresses supplied by Android's ConnectivityManager.
func (l *Local) Discover(addresses string) (string, error) {
	data, err := json.Marshal(bridge.DiscoverOn(strings.Split(addresses, ",")))
	return string(data), err
}
