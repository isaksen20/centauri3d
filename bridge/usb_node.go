package bridge

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"centauri3d/internal/usbpair"
)

const usbLocalAddress = "http://127.0.0.1:5000"
const localMoonrakerAddress = "http://127.0.0.1:7125"

func (d Device) endpoint() (*url.URL, error) {
	if (d.Kind == "moonraker" || d.Kind == "auto") && d.Address == localMoonrakerAddress {
		return url.Parse(localMoonrakerAddress)
	}
	if d.Kind != "marlin" {
		return printerURL(d.Address)
	}
	if d.Address == usbLocalAddress {
		return url.Parse(usbLocalAddress)
	}
	u, err := printerURL(d.Address)
	if err != nil || u.Scheme != "https" || u.Port() != usbpair.Port {
		return nil, errors.New("Bruk http://127.0.0.1:5000 for egen USB-skriver eller https://PI-IP:8555 for en USB-node")
	}
	return u, nil
}

func usbPin(value string) ([]byte, error) {
	value = strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(value))
	pin, err := hex.DecodeString(value)
	if err != nil || len(pin) != sha256.Size {
		return nil, errors.New("USB-noden krever sertifikatfingeravtrykket fra Pi-en")
	}
	return pin, nil
}

func usbNodeTransport(pin []byte) *http.Transport {
	transport := lanHTTP.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The explicitly enrolled certificate is the trust anchor.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) != 0 {
				cert := state.PeerCertificates[0]
				sum := sha256.Sum256(cert.Raw)
				now := time.Now()
				if subtle.ConstantTimeCompare(sum[:], pin) == 1 && !now.Before(cert.NotBefore) && !now.After(cert.NotAfter) {
					return nil
				}
			}
			return errors.New("USB-nodens sertifikat samsvarer ikke med fingeravtrykket")
		},
	}
	return transport
}

func (p *Printer) pinnedUSBTransport() (*http.Transport, error) {
	p.usbTransportMu.Lock()
	defer p.usbTransportMu.Unlock()
	if p.usbTransport == nil {
		pin, err := usbPin(p.Fingerprint)
		if err != nil {
			return nil, err
		}
		p.usbTransport = usbNodeTransport(pin)
	}
	return p.usbTransport, nil
}

// LocalUSBKey returns only a credential for the node's fixed loopback OctoPrint.
func (h *Hub) LocalUSBKey() string {
	h.Lock()
	defer h.Unlock()
	for _, printer := range h.printers {
		if printer.Kind == "marlin" && printer.Address == usbLocalAddress {
			return printer.Key
		}
	}
	return ""
}
