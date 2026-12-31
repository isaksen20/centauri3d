package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"centauri3d/internal/lanpair"
	qrcode "github.com/skip2/go-qrcode"
)

const invitationTTL = 10 * time.Minute

func publicPairAddress(ctx context.Context, port string) (string, error) {
	const service = "https://api.ipify.org"
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, service, nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("Kunne ikke hente offentlig IP. Sjekk at serveren kommer på internett.")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64))
	ip := net.ParseIP(strings.TrimSpace(string(body)))
	if err != nil || res.StatusCode != http.StatusOK || !lanpair.PublicIPv4(ip) {
		return "", errors.New("Fant ingen offentlig IPv4-adresse for fjernparing.")
	}
	return net.JoinHostPort(ip.String(), port), nil
}

func newInvitation(dir, address string) (lanpair.Invitation, error) {
	if address == "" {
		port := defaultPort
		var settings adminSettings
		if err := readJSONFile(filepath.Join(dir, "server-settings.json"), &settings); err == nil && settings.APIPort != "" {
			port = settings.APIPort
		}
		nets := lanpair.Interfaces()
		if len(nets) == 0 {
			return lanpair.Invitation{}, errors.New("Fant ingen lokal IPv4-adresse. Oppgi -address IP:port")
		}
		if len(nets) > 1 {
			var choices []string
			for _, n := range nets {
				choices = append(choices, net.JoinHostPort(n.IP.String(), port))
			}
			return lanpair.Invitation{}, fmt.Errorf("Serveren har flere lokaladresser. Velg -address: %s", strings.Join(choices, ", "))
		}
		address = net.JoinHostPort(nets[0].IP.String(), port)
	}
	if !lanpair.ValidAddress(address) {
		return lanpair.Invitation{}, errors.New("Oppgi en privat IPv4-adresse med port")
	}
	return storeInvitation(dir, address, false)
}

func inviteFilename(secret string, remote bool) string {
	if remote {
		return "remote-" + digest(secret)
	}
	return digest(secret)
}

func storeInvitation(dir, address string, remote bool) (lanpair.Invitation, error) {
	fingerprint, err := serverFingerprint(dir)
	if err != nil {
		return lanpair.Invitation{}, err
	}
	inv := lanpair.Invitation{Address: address, Fingerprint: fingerprint, Secret: token(24), Remote: remote}
	dir = filepath.Join(dir, "invites")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return inv, err
	}
	now := time.Now()
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > invitationTTL {
				os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	return inv, writeJSONFile(filepath.Join(dir, inviteFilename(inv.Secret, remote)), now.Add(invitationTTL))
}

func printInvitation(dir, address string) error {
	var c credentials
	if err := readJSONFile(filepath.Join(dir, "credentials.json"), &c); err != nil {
		return err
	}
	if c.Setup {
		return errors.New("Fullfør førstegangsoppsettet i kontrollpanelet før du parer appen")
	}
	inv, err := newInvitation(dir, address)
	if err != nil {
		return err
	}
	code, err := qrcode.New(inv.String(), qrcode.Medium)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSuffix(code.ToSmallString(true), "\n"), "\n") {
		fmt.Printf("\x1b[30;47m%s\x1b[0m\n", line)
	}
	fmt.Println("Skann på lokalnettet innen 10 minutter, eller lim inn engangskoden i Centauri3D.")
	fmt.Println(inv.String())
	return nil
}

func revokePairings(dir string) error {
	if err := writeJSONFile(filepath.Join(dir, "sessions.json"), map[string]session{}); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(dir, "invites"))
}

func consumeInvitation(dir, secret string, now time.Time) error {
	return consumeScopedInvitation(dir, secret, now, false)
}

func consumeScopedInvitation(dir, secret string, now time.Time, remote bool) error {
	if !lanpair.ValidSecret(secret) {
		return errors.New("Ugyldig engangsnøkkel")
	}
	name := filepath.Join(dir, "invites", inviteFilename(secret, remote))
	var expires time.Time
	if err := readJSONFile(name, &expires); err != nil || !now.Before(expires) {
		return errors.New("Paringskoden er utløpt eller brukt. Lag en ny kode på serveren.")
	}
	// Removal is atomic so only one concurrent redemption can succeed.
	if err := os.Remove(name); err != nil {
		return errors.New("Paringskoden er allerede brukt")
	}
	return nil
}

func (a *app) pairLocal(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !lanpair.FromLocalNetwork(net.ParseIP(host), lanpair.Interfaces()) {
		fail(w, 403, "En engangskode kan bare brukes på serverens lokalnett")
		return
	}
	a.pairInvitation(w, r, false)
}

func (a *app) pairInvitation(w http.ResponseWriter, r *http.Request, remote bool) {
	if a.setupPending() {
		fail(w, 403, "Fullfør førstegangsoppsettet i kontrollpanelet")
		return
	}
	var body struct{ Secret string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || !lanpair.ValidSecret(body.Secret) {
		fail(w, 400, "Ugyldig paringskode")
		return
	}
	if !a.allowed(r) {
		fail(w, 429, "For mange paringsforsøk. Prøv igjen om ett minutt.")
		return
	}
	a.pairingMu.Lock()
	defer a.pairingMu.Unlock()
	if err := consumeScopedInvitation(a.directory, body.Secret, time.Now(), remote); err != nil {
		fail(w, 401, err.Error())
		return
	}
	a.issuePairing(w)
}
