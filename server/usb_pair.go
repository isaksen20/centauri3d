package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/usbpair"
)

type usbPeer struct {
	Label          string
	IP             string
	Maintenance    bool `json:",omitempty"`
	InstallUpdates bool `json:",omitempty"`
	Shutdown       bool `json:",omitempty"`
}

type usbRequest struct {
	usbPeer
	SecretHash string
	State      string
	Token      string
	Expires    time.Time
}

type shownUSBPeer struct {
	ID string
	usbPeer
}

func (a *app) pendingUSBPeers() ([]shownUSBPeer, []shownUSBPeer) {
	a.Lock()
	defer a.Unlock()
	now := time.Now()
	var pending, paired []shownUSBPeer
	for id, r := range a.usbPending {
		if !now.Before(r.Expires) {
			delete(a.usbPending, id)
		} else if r.State == usbpair.Pending {
			pending = append(pending, shownUSBPeer{ID: id, usbPeer: r.usbPeer})
		}
	}
	for id, peer := range a.usbRole.Peers {
		paired = append(paired, shownUSBPeer{ID: id, usbPeer: peer})
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].Label < pending[j].Label })
	sort.Slice(paired, func(i, j int) bool { return paired[i].Label < paired[j].Label })
	return pending, paired
}

func (a *app) manageUSBPeer(action, id string) error {
	a.Lock()
	defer a.Unlock()
	if a.usbRole.Role != "node" {
		return errors.New("Serveren er ikke satt til USB-skrivernode")
	}
	switch action {
	case "approve", "deny":
		pending := a.usbPending[id]
		if pending == nil || !time.Now().Before(pending.Expires) || pending.State != usbpair.Pending {
			return errors.New("Tilkoblingsforespørselen er utløpt eller allerede behandlet")
		}
		if action == "approve" {
			pending.State = usbpair.Approved
		} else {
			pending.State = usbpair.Denied
		}
	case "revoke", "maintenance-on", "maintenance-off", "install-on", "install-off", "shutdown-on", "shutdown-off":
		next := a.usbRole
		next.Peers = maps.Clone(next.Peers)
		peer, ok := next.Peers[id]
		if !ok {
			return errors.New("Tilkoblingen finnes ikke lenger")
		}
		if action == "revoke" {
			delete(next.Peers, id)
		} else {
			switch action {
			case "maintenance-on":
				peer.Maintenance = true
			case "maintenance-off":
				peer.Maintenance, peer.InstallUpdates, peer.Shutdown = false, false, false
			case "install-on", "shutdown-on":
				if !peer.Maintenance {
					return errors.New("Aktiver vedlikeholdstilgang først")
				}
				if action == "install-on" {
					peer.InstallUpdates = true
				} else {
					peer.Shutdown = true
				}
			case "install-off":
				peer.InstallUpdates = false
			case "shutdown-off":
				peer.Shutdown = false
			}
			next.Peers[id] = peer
		}
		if next.SlicerIssuer == id && !next.Peers[id].Maintenance {
			next.SlicerDigest, next.SlicerIssuer = "", ""
		}
		if err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), next); err != nil {
			return errors.New("Kunne ikke lagre tilgangen")
		}
		a.usbRole = next
	default:
		return errors.New("Ukjent handling for USB-node")
	}
	return nil
}

func (a *app) usbPairAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var request usbpair.Request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request) != nil || !lanpair.ValidSecret(request.Secret) {
		fail(w, http.StatusBadRequest, "Ugyldig USB-forespørsel")
		return
	}
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	a.Lock()
	defer a.Unlock()
	if a.usbRole.Role != "node" || a.usbRole.Key == "" {
		http.NotFound(w, r)
		return
	}
	now := time.Now()
	for id, pending := range a.usbPending {
		if !now.Before(pending.Expires) {
			delete(a.usbPending, id)
		}
	}
	switch r.URL.Path {
	case "/node/pair":
		if !a.usbReady.Load() {
			fail(w, http.StatusConflict, "USB-skriveren er ikke tilkoblet OctoPrint")
			return
		}
		if len(a.usbPending) >= 12 || len(a.usbRole.Peers) >= 32 {
			fail(w, http.StatusTooManyRequests, "Fjern gamle USB-tilkoblinger eller prøv igjen senere")
			return
		}
		label := strings.TrimSpace(request.Label)
		if label == "" || len(label) > 120 || strings.ContainsFunc(label, unicode.IsControl) {
			label = "Centauri3D"
		}
		id := usbpair.Secret()
		if a.usbPending == nil {
			a.usbPending = make(map[string]*usbRequest)
		}
		a.usbPending[id] = &usbRequest{usbPeer: usbPeer{Label: label, IP: peer}, SecretHash: digest(request.Secret),
			State: usbpair.Pending, Expires: now.Add(usbpair.Lifetime)}
		jsonReply(w, http.StatusCreated, usbpair.Reply{ID: id, State: usbpair.Pending})
	case "/node/pair/status":
		pending := a.usbPending[request.ID]
		if pending == nil || pending.IP != peer ||
			subtle.ConstantTimeCompare([]byte(pending.SecretHash), []byte(digest(request.Secret))) != 1 {
			http.NotFound(w, r)
			return
		}
		if pending.State == usbpair.Approved && pending.Token == "" {
			if len(a.usbRole.Peers) >= 32 {
				fail(w, http.StatusTooManyRequests, "Fjern en tidligere USB-tilkobling først")
				return
			}
			token := usbpair.TokenPrefix + usbpair.Secret()
			next := a.usbRole
			next.Peers = maps.Clone(next.Peers)
			if next.Peers == nil {
				next.Peers = make(map[string]usbPeer)
			}
			next.Peers[digest(token)] = pending.usbPeer
			if err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), next); err != nil {
				fail(w, http.StatusInternalServerError, "Kunne ikke lagre USB-tilkoblingen")
				return
			}
			a.usbRole, pending.Token = next, token
		}
		if pending.Token != "" {
			if _, stillAllowed := a.usbRole.Peers[digest(pending.Token)]; !stillAllowed {
				jsonReply(w, http.StatusOK, usbpair.Reply{State: usbpair.Denied})
				return
			}
		}
		jsonReply(w, http.StatusOK, usbpair.Reply{State: pending.State, Token: pending.Token})
	default:
		http.NotFound(w, r)
	}
}

func (a *app) usbConnect(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		if r.Method == http.MethodPost {
			fail(w, http.StatusUnauthorized, "Logg inn på nytt")
		} else {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
		}
		return
	}
	id := r.URL.Query().Get("request")
	setup := r.URL.Query().Get("setup")
	message := "Venter på godkjenning."
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(session.CSRF)) != 1 {
			fail(w, http.StatusForbidden, "Ugyldig skjemaøkt")
			return
		}
		id = r.PostForm.Get("request")
		setup = r.PostForm.Get("setup")
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		progress, err := a.hub.CheckUSBPair(r.Context(), id)
		destination := "/admin#printers"
		if progress.State == usbpair.Approved && progress.Printer != nil && setup != "" {
			destination = profileSetupLocation(progress.Printer.ID, setup)
		}
		if r.Header.Get("Accept") == "application/json" {
			if err != nil {
				fail(w, http.StatusUnprocessableEntity, err.Error())
			} else {
				jsonReply(w, http.StatusOK, struct {
					bridge.USBPairProgress
					Next string `json:"next"`
				}{progress, destination})
			}
			return
		}
		if err != nil {
			message = err.Error()
		} else if progress.State == usbpair.Approved {
			http.Redirect(w, r, destination, http.StatusSeeOther)
			return
		} else if progress.State == usbpair.Denied {
			message = "Tilkoblingen ble avvist på USB-skrivernoden."
		}
	}
	target, err := url.Parse(a.hub.USBPairAddress(id))
	if err != nil || target.Hostname() == "" {
		http.Error(w, "Tilkoblingen er utløpt. Gå tilbake og legg til skriveren på nytt.", http.StatusNotFound)
		return
	}
	node := url.URL{Scheme: "https", Host: net.JoinHostPort(target.Hostname(), defaultAdminPort), Path: "/admin/usb"}
	destination := "/admin#printers"
	if setup != "" {
		setup = controlView(setup)
		destination = controlLocation(setup)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminPage.ExecuteTemplate(w, "usb-connect.html", struct{ CSRF, ID, Node, Message, Setup, Destination string }{
		session.CSRF, id, node.String(), message, setup, destination,
	}); err != nil {
		log.Printf("Kunne ikke vise tilkobling til USB-node: %v", err)
	}
}
