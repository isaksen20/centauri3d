package main

import (
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
)

const octoSlicerPort = "8557"

func ipFromAddr(address string) net.IP {
	host, _, _ := net.SplitHostPort(address)
	return net.ParseIP(host)
}

func slicerLocalPeer(address string) bool {
	ip := ipFromAddr(address)
	return ip.IsLoopback() || lanpair.FromLocalNetwork(ip, lanpair.Interfaces())
}

func slicerAPIAllowed(method, endpoint string) bool {
	switch endpoint {
	case "/api/version", "/api/connection", "/api/printer":
		return method == http.MethodGet
	case "/api/files/local":
		return method == http.MethodGet || method == http.MethodPost
	}
	return false
}

func (config usbRole) octoSlicerKeyActive() bool {
	return config.Role == "node" && config.Key != "" && config.SlicerDigest != "" &&
		(config.SlicerIssuer == "" || config.Peers[config.SlicerIssuer].Maintenance)
}

func (a *app) octoSlicerProxy(proxy http.Handler) http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		config := a.usbConfig()
		if a.setupPending() || !config.octoSlicerKeyActive() ||
			r.TLS == nil || !slicerLocalPeer(r.RemoteAddr) || r.Header.Get("Forwarded") != "" ||
			r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" ||
			r.URL.RawPath != "" || !slicerAPIAllowed(r.Method, r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		key := r.Header.Get("X-Api-Key")
		if len(key) != 43 || subtle.ConstantTimeCompare([]byte(config.SlicerDigest), []byte(digest(key))) != 1 {
			fail(w, http.StatusUnauthorized, "Oppgi API-nøkkelen fra nodens slicerinnstillinger")
			return
		}
		if r.Method == http.MethodPost {
			if !a.maintenanceRequest(w) {
				return
			}
			defer a.maintenance.leave()
		}
		// Only the exact OctoPrint API routes above can receive the node's key.
		r.Header.Set("X-Api-Key", config.Key)
		r.Header.Del("Cookie")
		r.Body = http.MaxBytesReader(w, r.Body, bridge.MaxUpload+(2<<20))
		proxy.ServeHTTP(w, r)
	}))
}

func (a *app) changeOctoSlicer(action, issuer string) (bridge.OctoSlicerAccess, error) {
	var status bridge.OctoSlicerAccess
	if action != "" && action != "create" && action != "revoke" {
		return status, errors.New("Ukjent handling for slicertilgang")
	}
	if !a.octoSlicerListening.Load() && action != "revoke" {
		return status, errors.New("Slicerporten er utilgjengelig på noden")
	}
	if action != "revoke" {
		pem, err := a.octoSlicerTLS.authority(a.directory)
		if err != nil {
			return status, errors.New("Kunne ikke åpne nodens slicersertifikat")
		}
		status.Certificate = pem
	}
	a.Lock()
	defer a.Unlock()
	next := a.usbRole
	if next.Role != "node" || next.Key == "" {
		return bridge.OctoSlicerAccess{}, errors.New("Noden må være satt opp med OctoPrint")
	}
	if issuer != "" && !next.Peers[issuer].Maintenance {
		return bridge.OctoSlicerAccess{}, errors.New("Hovedserveren mangler vedlikeholdstilgang")
	}
	switch action {
	case "create":
		status.Key = token(32)
		next.SlicerDigest, next.SlicerIssuer = digest(status.Key), issuer
	case "revoke":
		next.SlicerDigest, next.SlicerIssuer = "", ""
	}
	if action != "" {
		if err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), next); err != nil {
			return bridge.OctoSlicerAccess{}, errors.New("Kunne ikke lagre slicertilgangen på noden")
		}
		a.usbRole = next
	}
	status.Enabled = next.octoSlicerKeyActive()
	return status, nil
}

func (a *app) nodeOctoSlicer(w http.ResponseWriter, r *http.Request, issuer string) {
	action := ""
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var err error
		action, err = parseOctoSlicerAction(r.URL.Query().Get("action"))
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	reply, err := a.changeOctoSlicer(action, issuer)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonReply(w, http.StatusOK, reply)
}

func parseOctoSlicerAction(value string) (string, error) {
	if value != "create" && value != "revoke" {
		return "", errors.New("Velg opprett eller fjern API-nøkkel")
	}
	return value, nil
}

func (a *app) octoSlicerSettings(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin#settings", http.StatusSeeOther)
		return
	}
	id := r.URL.Query().Get("id")
	name := "Denne noden"
	var ip net.IP
	if id != "" {
		for _, node := range a.nodeUpdateRows() {
			if node.ID == id {
				ip = net.ParseIP(node.Address)
				name = node.Name
				break
			}
		}
		if !lanpair.Private(ip) {
			http.NotFound(w, r)
			return
		}
	} else {
		if a.usbConfig().Role != "node" {
			http.NotFound(w, r)
			return
		}
		bound, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		if bound != nil {
			ip = ipFromAddr(bound.String())
		}
		ip = preferredLANAddress(ip)
	}
	action := ""
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
		var err error
		action, err = parseOctoSlicerAction(r.PostForm.Get("action"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	var access bridge.OctoSlicerAccess
	var err error
	if !lanpair.Private(ip) {
		err = errors.New("Fant ingen lokal IPv4-adresse for sliceren")
	} else if id != "" {
		access, err = a.hub.NodeOctoSlicer(r.Context(), id, action)
	} else {
		access, err = a.changeOctoSlicer(action, "")
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("certificate") == "1" && r.Method == http.MethodGet {
		if err != nil || access.Certificate == "" {
			http.Error(w, "Kunne ikke hente slicersertifikatet", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/x-pem-file")
		w.Header().Set("Content-Disposition", `attachment; filename="centauri3d-octoprint-`+ip.String()+`.pem"`)
		_, _ = w.Write([]byte(access.Certificate))
		return
	}
	formURL := "/admin/octoprint-slicer?" + url.Values{"id": {id}}.Encode()
	data := struct {
		Name, CSRF, Address, FormURL, Error string
		Key                                 string
		Enabled                             bool
	}{Name: name, CSRF: session.CSRF, FormURL: formURL, Key: access.Key, Enabled: access.Enabled}
	if ip != nil {
		data.Address = "https://" + net.JoinHostPort(ip.String(), octoSlicerPort)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		data.Error = err.Error()
		w.WriteHeader(http.StatusUnprocessableEntity)
	} else if action != "" {
		log.Printf("OctoPrint API for slicere: %s for %q", action, name)
	}
	if err := adminPage.ExecuteTemplate(w, "octo-slicer.html", data); err != nil {
		log.Printf("Kunne ikke vise slicertilgang: %v", err)
	}
}
