package main

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"path/filepath"

	"centauri3d/bridge"
)

type nodeAccessChange struct {
	bridge.NodeAccess
	Password     string `json:"password"`
	NodePassword string `json:"node_password"`
}

func peerNodeAccess(peer usbPeer) bridge.NodeAccess {
	return bridge.NodeAccess{Maintenance: peer.Maintenance, Install: peer.InstallUpdates, Shutdown: peer.Shutdown}
}

func (a *app) nodePeerAccess(w http.ResponseWriter, r *http.Request, id string, peer usbPeer) {
	if r.Method == http.MethodGet {
		jsonReply(w, http.StatusOK, peerNodeAccess(peer))
		return
	}
	if r.Method != http.MethodPut {
		http.NotFound(w, r)
		return
	}
	var change nodeAccessChange
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&change) != nil || (!change.Maintenance && (change.Install || change.Shutdown)) {
		fail(w, http.StatusBadRequest, "Velg vedlikeholdstilgang før installasjon eller avslutning")
		return
	}
	actor, ok := a.checkMaintenancePassword(w, r, change.Password)
	if !ok {
		return
	}
	a.Lock()
	defer a.Unlock()
	next := a.usbRole
	peer, exists := next.Peers[id]
	if next.Role != "node" || !exists {
		http.NotFound(w, r)
		return
	}
	next.Peers = maps.Clone(next.Peers)
	peer.Maintenance, peer.InstallUpdates, peer.Shutdown = change.Maintenance, change.Install, change.Shutdown
	next.Peers[id] = peer
	if next.SlicerIssuer == id && !peer.Maintenance {
		next.SlicerDigest, next.SlicerIssuer = "", ""
	}
	if err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), next); err != nil {
		fail(w, http.StatusInternalServerError, "Kunne ikke lagre nodetilgangene")
		return
	}
	a.usbRole = next
	log.Printf("Nodetilganger for %q ble endret etter bekreftelse av %q", peer.Label, actor)
	jsonReply(w, http.StatusOK, peerNodeAccess(peer))
}

func (a *app) manageNodeAccess(w http.ResponseWriter, r *http.Request) {
	var change nodeAccessChange
	var access *bridge.NodeAccess
	if r.Method == http.MethodPost {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&change) != nil || len(change.NodePassword) == 0 || len(change.NodePassword) > 256 {
			fail(w, http.StatusBadRequest, "Oppgi nodens administratorpassord")
			return
		}
		access = &change.NodeAccess
	}
	result, err := a.hub.NodeAccess(r.Context(), r.URL.Query().Get("id"), change.NodePassword, access)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, result)
}

func (a *app) manageNodeAccessWeb(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt")
		return
	}
	if r.Method == http.MethodPost && subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.Header.Get("X-Centauri3D-CSRF"))) != 1 {
		fail(w, http.StatusForbidden, "Ugyldig skjemaøkt")
		return
	}
	a.manageNodeAccess(w, r)
}
