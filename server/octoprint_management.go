package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"regexp"
	"slices"
	"time"

	"centauri3d/bridge"
)

//go:embed octoplugins/*.py
var octoPluginFiles embed.FS

var octoPluginCatalog = []bridge.OctoPlugin{{
	Key: "centauri3d_job_history", Name: "Centauri3D Job History", Version: "1.0.0",
	Description: "Local journal of completed, failed and cancelled print jobs.",
}}

var octoPluginID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)

type octoPluginEntry struct {
	bridge.OctoPlugin
	Manageable       bool   `json:"managable"`
	Origin           string `json:"origin"`
	Blocked          bool   `json:"blocklisted"`
	ForcedDisabled   bool   `json:"forced_disabled"`
	Incompatible     bool   `json:"incompatible"`
	PendingEnable    bool   `json:"pending_enable"`
	PendingDisable   bool   `json:"pending_disable"`
	PendingInstall   bool   `json:"pending_install"`
	PendingUninstall bool   `json:"pending_uninstall"`
}

func (p octoPluginEntry) public() bridge.OctoPlugin {
	entry := p.OctoPlugin
	switch {
	case p.PendingUninstall:
		entry.Pending = "uninstall"
	case p.PendingInstall:
		entry.Pending = "install"
	case p.PendingDisable:
		entry.Pending = "disable"
	case p.PendingEnable:
		entry.Pending = "enable"
	}
	entry.CanUninstall = p.Manageable && !p.Bundled && p.Origin == "folder" && !p.PendingUninstall
	entry.CanToggle = p.Manageable && !p.Bundled && !p.Blocked && !p.ForcedDisabled && !p.Incompatible && entry.Pending == ""
	return entry
}

type octoManager struct {
	key string
}

func (o octoManager) request(ctx context.Context, method, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:5000"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", o.key)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Api-Version", "2.0.0")
	res, err := usbSerialHTTP.Do(req)
	if err != nil {
		return errors.New("Fikk ikke kontakt med OctoPrint på noden")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return errors.New("OctoPrint-nøkkelen på noden mangler tilgang til dette valget")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("OctoPrint avviste handlingen (HTTP %d)", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
}

func (o octoManager) post(ctx context.Context, path string, data, out any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return o.request(ctx, http.MethodPost, path, "application/json", bytes.NewReader(body), out)
}

func (o octoManager) readPlugins(ctx context.Context) ([]octoPluginEntry, string, bool, error) {
	var reply struct {
		Version  string            `json:"octoprint"`
		SafeMode bool              `json:"safe_mode"`
		Plugins  []octoPluginEntry `json:"plugins"`
	}
	err := o.request(ctx, http.MethodGet, "/plugin/pluginmanager/plugins", "", nil, &reply)
	return reply.Plugins, reply.Version, reply.SafeMode, err
}

func (o octoManager) status(ctx context.Context, canChange, canInstall bool) (bridge.OctoManagement, error) {
	result := bridge.OctoManagement{Plugins: []bridge.OctoPlugin{}, Catalog: octoPluginCatalog,
		CanChange: canChange, CanInstall: canInstall, CanRestart: canInstall && installerAvailable()}
	plugins, version, safeMode, err := o.readPlugins(ctx)
	if err != nil {
		return result, err
	}
	result.Version, result.SafeMode = version, safeMode
	connection, err := octoSerial(ctx, usbSerialHTTP, octoConnectionURL, o.key, "", 0)
	if err == nil {
		result.State, result.Port, result.Baud, result.AutoConnect = connection.Current.State, connection.Current.Port,
			connection.Current.Baudrate, connection.Options.Autoconnect
	} else {
		result.CanChange, result.CanInstall, result.CanRestart = false, false, false
	}
	for _, entry := range plugins {
		result.Plugins = append(result.Plugins, entry.public())
		if entry.Key == "centauri3d_job_history" && entry.Enabled {
			var history struct{ Jobs []bridge.OctoJob }
			if o.request(ctx, http.MethodGet, "/api/plugin/centauri3d_job_history", "", nil, &history) == nil {
				result.Jobs = history.Jobs
			}
		}
	}
	return result, nil
}

func (o octoManager) install(ctx context.Context, key string) error {
	if !slices.ContainsFunc(octoPluginCatalog, func(plugin bridge.OctoPlugin) bool { return plugin.Key == key }) {
		return errors.New("Velg en plugin fra Centauri3D-katalogen")
	}
	name := key + ".py"
	code, err := octoPluginFiles.ReadFile("octoplugins/" + name)
	if err != nil {
		return err
	}
	var data bytes.Buffer
	form := multipart.NewWriter(&data)
	file, err := form.CreateFormFile("file", name)
	if err != nil {
		return err
	}
	if _, err := file.Write(code); err != nil {
		return err
	}
	if err := form.Close(); err != nil {
		return err
	}
	if err := o.request(ctx, http.MethodPost, "/plugin/pluginmanager/upload_file", form.FormDataContentType(), &data, nil); err != nil {
		return err
	}
	for {
		plugins, _, _, err := o.readPlugins(ctx)
		if err == nil && slices.ContainsFunc(plugins, func(plugin octoPluginEntry) bool { return plugin.Key == key }) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("OctoPrint har ikke bekreftet installasjonen. Oppdater pluginlisten før du prøver igjen")
		case <-time.After(750 * time.Millisecond):
		}
	}
}

func (o octoManager) act(ctx context.Context, action bridge.OctoAction) (string, error) {
	switch action.Action {
	case "autoconnect":
		options := bridge.Object{"printerConnection": bridge.Object{"autoconnect": *action.AutoConnect}}
		return "", o.post(ctx, "/api/settings", options, nil)
	case "restart":
		if !installerAvailable() {
			return "", errors.New("Oppdateringsagenten på noden er ikke tilgjengelig")
		}
		if err := sendAgentRequest(ctx, updateAgentSocket, agentRequest{Action: "restart-octoprint", Version: "octoprint"}, nil); err != nil {
			return "", err
		}
		for {
			if _, err := octoSerial(ctx, usbSerialHTTP, octoConnectionURL, o.key, "", 0); err == nil {
				return "OctoPrint har startet på nytt.", nil
			}
			select {
			case <-ctx.Done():
				return "OctoPrint starter på nytt. Oppdater visningen om litt.", nil
			case <-time.After(time.Second):
			}
		}
	}
	plugins, _, safeMode, err := o.readPlugins(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(plugins, func(plugin octoPluginEntry) bool { return plugin.Key == action.Plugin })
	if action.Action == "install" {
		if safeMode {
			return "", errors.New("Start OctoPrint i vanlig modus før installasjon")
		}
		if i >= 0 {
			return "", errors.New("Pluginen finnes allerede på denne noden")
		}
		return "", o.install(ctx, action.Plugin)
	}
	if i < 0 {
		return "", errors.New("Fant ikke pluginen på denne noden")
	}
	entry := plugins[i].public()
	if (action.Action == "uninstall" && !entry.CanUninstall) || (action.Action != "uninstall" && !entry.CanToggle) {
		return "", errors.New("OctoPrint tillater ikke denne handlingen for pluginen")
	}
	var result struct {
		Result    bool
		Restart   bool `json:"needs_restart"`
		Reconnect bool `json:"needs_reconnect"`
	}
	err = o.post(ctx, "/api/plugin/pluginmanager", bridge.Object{"command": action.Action, "plugin": action.Plugin}, &result)
	if err != nil {
		return "", err
	}
	if !result.Result {
		return "", errors.New("OctoPrint kunne ikke fullføre pluginhandlingen")
	}
	if result.Restart {
		return "Start OctoPrint på nytt for å aktivere endringen.", nil
	}
	if result.Reconnect {
		return "Koble skriveren til på nytt for å aktivere endringen.", nil
	}
	return "", nil
}

func validOctoAction(action bridge.OctoAction) bool {
	switch action.Action {
	case "autoconnect":
		return action.AutoConnect != nil && action.Plugin == ""
	case "restart":
		return action.AutoConnect == nil && action.Plugin == ""
	case "install", "uninstall", "enable", "disable":
		return action.AutoConnect == nil && octoPluginID.MatchString(action.Plugin)
	}
	return false
}

func (a *app) readOctoAction(w http.ResponseWriter, r *http.Request) (*bridge.OctoAction, bool) {
	if r.Method == http.MethodGet {
		return nil, true
	}
	var action bridge.OctoAction
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&action) != nil || !validOctoAction(action) {
		fail(w, http.StatusBadRequest, "Ugyldig OctoPrint-handling")
		return nil, false
	}
	return &action, true
}

func (a *app) octoManagementAPI(w http.ResponseWriter, r *http.Request) {
	action, ok := a.readOctoAction(w, r)
	if !ok {
		return
	}
	id := r.URL.Query().Get("id")
	if a.hub.IsLocalUSB(id) {
		a.serveOctoManagement(w, r, action, true, a.administratorName())
		return
	}
	reply, err := a.hub.NodeOctoManagement(r.Context(), id, action)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, reply)
}

func (a *app) serveOctoManagement(w http.ResponseWriter, r *http.Request, action *bridge.OctoAction, canInstall bool, actor string) {
	config := a.usbConfig()
	if config.Role != "node" || config.Key == "" {
		fail(w, http.StatusNotFound, "Noden mangler et aktivt OctoPrint-oppsett")
		return
	}
	manager := octoManager{key: config.Key}
	var notice string
	if action != nil {
		if !canInstall && action.Action != "autoconnect" {
			fail(w, http.StatusForbidden, "Gi hovedserveren installasjonstilgang for å administrere plugins")
			return
		}
		if !a.maintenance.arm() {
			fail(w, http.StatusConflict, "Vent til pågående skriverhandlinger er ferdige")
			return
		}
		defer a.maintenance.disarm()
		// Hold the node's maintenance lock even if the app closes mid-install.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
		defer cancel()
		if installState(updateAgentState).BlocksWork() || !a.printersIdle(ctx, true) {
			fail(w, http.StatusConflict, "Vent til skriveren er ledig og systemoppdateringen er ferdig")
			return
		}
		var err error
		notice, err = manager.act(ctx, *action)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		log.Printf("OctoPrint-handling %s for %q på noden, bekreftet av %q", action.Action, action.Plugin, actor)
	}
	if action != nil && action.Action == "restart" {
		jsonReply(w, http.StatusOK, bridge.OctoManagement{Notice: notice})
		return
	}
	report, err := manager.status(r.Context(), true, canInstall)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	report.Notice = notice
	jsonReply(w, http.StatusOK, report)
}

func (a *app) webOctoManagement(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !a.controlMutation(w, r) {
			return
		}
	} else if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt")
		return
	}
	a.octoManagementAPI(w, r)
}
