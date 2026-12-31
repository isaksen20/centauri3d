package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"

	"centauri3d/internal/updates"
)

var appUpdates updates.Checker

func AppUpdate(installed string, refresh bool) (string, error) {
	result, err := appUpdates.Check(context.Background(), "android", installed, refresh)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(result)
	return string(data), err
}

func DownloadUpdate(installed, file string) error {
	result, err := appUpdates.Check(context.Background(), "android", installed, false)
	if err != nil {
		return err
	}
	if !result.Available {
		return errors.New("Denne appversjonen er allerede oppdatert")
	}
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(updates.Download(context.Background(), result.Latest, out), out.Close())
	if err != nil {
		os.Remove(file)
	}
	return err
}

func (r *Remote) ServerUpdate() (string, error) {
	data, err := r.request("GET", "/v1/update", "", nil, 0)
	return string(data), err
}

func (r *Remote) ServerUpdateAction(action, version, password string) error {
	return r.maintenanceAction("/v1/update", action, version, password)
}

func (r *Remote) NodeUpdate(id string) (string, error) {
	data, err := r.request("GET", "/v1/update/node?id="+url.QueryEscape(id), "", nil, 0)
	return string(data), err
}

func (r *Remote) NodeUpdateAction(id, action, version, password string) error {
	return r.maintenanceAction("/v1/update/node?id="+url.QueryEscape(id), action, version, password)
}

func (r *Remote) NodeAccess(id string) (string, error) {
	data, err := r.request("GET", "/v1/update/node-access?id="+url.QueryEscape(id), "", nil, 0)
	return string(data), err
}

func (r *Remote) SetNodeAccess(id, nodePassword string, maintenance, install, shutdown bool) error {
	data, err := json.Marshal(map[string]any{
		"node_password": nodePassword,
		"maintenance":   maintenance, "install": install, "shutdown": shutdown,
	})
	if err != nil {
		return err
	}
	_, err = r.request("POST", "/v1/update/node-access?id="+url.QueryEscape(id), "application/json", bytes.NewReader(data), int64(len(data)))
	return err
}

func (r *Remote) maintenanceAction(path, action, version, password string) error {
	data, err := json.Marshal(struct {
		Action   string `json:"action"`
		Version  string `json:"version"`
		Password string `json:"password,omitempty"`
	}{action, version, password})
	if err != nil {
		return err
	}
	_, err = r.request("POST", path, "application/json", bytes.NewReader(data), int64(len(data)))
	return err
}

func (r *Remote) InstallAddonUpdate(node, addon string) error {
	data, err := json.Marshal(map[string]string{"node": node, "addon": addon})
	if err != nil {
		return err
	}
	_, err = r.request("POST", "/v1/update/addons", "application/json", bytes.NewReader(data), int64(len(data)))
	return err
}
