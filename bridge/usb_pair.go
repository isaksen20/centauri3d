package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"centauri3d/internal/lanpair"
	"centauri3d/internal/usbpair"
)

type usbEnrollment struct {
	sync.Mutex
	device   Device
	address  string
	id       string
	secret   string
	expires  time.Time
	finished *Device
}

type USBPairProgress struct {
	ID      string  `json:"id,omitempty"`
	State   string  `json:"state"`
	Address string  `json:"address,omitempty"`
	Printer *Device `json:"printer,omitempty"`
}

func usbPairAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if lanpair.Private(net.ParseIP(s)) {
		s = net.JoinHostPort(s, usbpair.Port)
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := (Device{Kind: "marlin", Address: s}).endpoint()
	if err != nil || u.Scheme != "https" {
		return "", errors.New("Oppgi IP-adressen til USB-noden")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// Read only the initial certificate. No HTTP request or credential is sent on
// this bootstrap socket. All subsequent requests pin this certificate, and
// the actual printer node requires approval from its own signed-in admin.
func usbInitialPin(ctx context.Context, address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config:    &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true},
	}
	conn, err := dialer.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return "", errors.New("Fikk ikke kontakt med USB-noden")
	}
	defer conn.Close()
	peers := conn.(*tls.Conn).ConnectionState().PeerCertificates
	if len(peers) == 0 {
		return "", errors.New("USB-noden mangler TLS-sertifikat")
	}
	sum := sha256.Sum256(peers[0].Raw)
	return hex.EncodeToString(sum[:]), nil
}

func usbPairRequest(ctx context.Context, d Device, path string, payload usbpair.Request) (usbpair.Reply, error) {
	var reply usbpair.Reply
	pin, err := usbPin(d.Fingerprint)
	if err != nil {
		return reply, err
	}
	wire, err := json.Marshal(payload)
	if err != nil {
		return reply, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Address+path, bytes.NewReader(wire))
	if err != nil {
		return reply, err
	}
	req.Header.Set("Content-Type", "application/json")
	transport := usbNodeTransport(pin)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return reply, errors.New("Fikk ikke bekreftet forbindelsen til USB-noden")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
		if err := json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&reply); err == nil {
			return reply, nil
		}
	case http.StatusNotFound:
		if path == "/node/pair" {
			return reply, errors.New("USB-noden tilbyr ikke godkjenning. Oppdater Pi-en og sjekk serverrollen.")
		}
	case http.StatusTooManyRequests:
		return reply, errors.New("USB-noden venter på godkjenning av andre tilkoblinger")
	case http.StatusConflict:
		return reply, errors.New("Koble Marlin-skriveren til OctoPrint før du legger til noden")
	}
	return reply, errors.New("USB-noden godtok ikke tilkoblingen")
}

func (h *Hub) StartUSBPair(ctx context.Context, address, name, label string) (USBPairProgress, error) {
	address, err := usbPairAddress(address)
	if err != nil {
		return USBPairProgress{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Marlin USB"
	}
	if len(name) > 180 || strings.ContainsFunc(name, unicode.IsControl) {
		return USBPairProgress{}, errors.New("Ugyldig skrivernavn")
	}
	h.Lock()
	for id, p := range h.usbPairs {
		if time.Now().After(p.expires) {
			delete(h.usbPairs, id)
		}
	}
	if len(h.usbPairs) >= 12 {
		h.Unlock()
		return USBPairProgress{}, errors.New("For mange ventende USB-tilkoblinger")
	}
	if h.usbPairs == nil {
		h.usbPairs = make(map[string]*usbEnrollment)
	}
	pendingID := usbpair.Secret()
	attempt := &usbEnrollment{address: address, expires: time.Now().Add(usbpair.Lifetime), secret: usbpair.Secret()}
	attempt.Lock()
	h.usbPairs[pendingID] = attempt
	h.Unlock()
	defer attempt.Unlock()
	success := false
	defer func() {
		if !success {
			h.Lock()
			delete(h.usbPairs, pendingID)
			h.Unlock()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	pin, err := usbInitialPin(ctx, address)
	if err != nil {
		return USBPairProgress{}, err
	}
	attempt.device = Device{Kind: "marlin", Name: name, Address: address, Fingerprint: pin}
	reply, err := usbPairRequest(ctx, attempt.device, "/node/pair", usbpair.Request{Secret: attempt.secret, Label: label})
	if err != nil {
		return USBPairProgress{}, err
	}
	if !lanpair.ValidSecret(reply.ID) || reply.State != usbpair.Pending {
		return USBPairProgress{}, errors.New("USB-noden returnerte en ugyldig tilkobling")
	}
	attempt.id = reply.ID
	success = true
	return USBPairProgress{ID: pendingID, State: usbpair.Pending, Address: address}, nil
}

func (h *Hub) USBPairAddress(id string) string {
	h.Lock()
	defer h.Unlock()
	if attempt := h.usbPairs[id]; attempt != nil && time.Now().Before(attempt.expires) {
		return attempt.address
	}
	return ""
}

func (h *Hub) CheckUSBPair(ctx context.Context, id string) (USBPairProgress, error) {
	h.Lock()
	attempt := h.usbPairs[id]
	h.Unlock()
	if attempt == nil || time.Now().After(attempt.expires) {
		return USBPairProgress{}, errors.New("Tilkoblingsforespørselen er utløpt. Legg til skriveren på nytt.")
	}
	attempt.Lock()
	defer attempt.Unlock()
	result := USBPairProgress{ID: id, Address: attempt.device.Address}
	if attempt.finished != nil {
		result.State, result.Printer = usbpair.Approved, attempt.finished
		return result, nil
	}
	reply, err := usbPairRequest(ctx, attempt.device, "/node/pair/status", usbpair.Request{ID: attempt.id, Secret: attempt.secret})
	if err != nil {
		return result, err
	}
	result.State = reply.State
	switch reply.State {
	case usbpair.Pending, usbpair.Denied:
		return result, nil
	case usbpair.Approved:
		if usbpair.ValidToken(reply.Token) {
			printer := attempt.device
			printer.Key = reply.Token
			for _, existing := range h.List() {
				if existing.Kind == "marlin" && (existing.Address == printer.Address || strings.EqualFold(existing.Fingerprint, printer.Fingerprint)) {
					printer.ID, printer.Name = existing.ID, existing.Name
					if err := h.Update(printer, false); err != nil {
						return result, err
					}
					printer.Profile = existing.Profile
					safe := public(printer)
					attempt.finished, result.Printer = &safe, &safe
					return result, nil
				}
			}
			safe, err := h.Add(printer)
			if err != nil {
				return result, err
			}
			attempt.finished, result.Printer = &safe, &safe
			return result, nil
		}
	}
	return result, errors.New("USB-noden returnerte ugyldig tilkoblingsstatus")
}
