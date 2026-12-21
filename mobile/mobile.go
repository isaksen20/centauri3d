package mobile

import (
	"context"
	"encoding/json"
	"os"
	"strings"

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
	v, err := l.hub.Call(op, id, []byte(input))
	if err != nil {
		return "", err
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
