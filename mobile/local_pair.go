package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
)

func DiscoverServers(addresses string) (string, error) {
	offers, err := lanpair.Discover(strings.Split(addresses, ","))
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(offers)
	return string(b), err
}

type Pairing struct {
	Address     string
	Fingerprint string
	Token       string
}

func PairLocal(code, discovered string) (*Pairing, error) {
	i, err := lanpair.Parse(code)
	if err != nil {
		return nil, err
	}
	if !i.Remote && discovered != "" && !lanpair.ValidAddress(discovered) {
		return nil, errors.New("Ugyldig lokal serveradresse")
	}
	// A discovered address saves typing. Only the out-of-band pin is trusted.
	address := i.Address
	path := "/v1/pair/local"
	if i.Remote {
		path = "/v1/pair/remote"
	} else if discovered != "" {
		address = discovered
	}
	r, err := Connect(address, i.Fingerprint, "")
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(bridge.Object{"secret": i.Secret})
	b, err := r.request("POST", path, "application/json", bytes.NewReader(body), int64(len(body)))
	if err != nil {
		var networkErr net.Error
		if i.Remote && (errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
			_, port, _ := net.SplitHostPort(address)
			return nil, errors.New("Fikk ikke kontakt med serveren. Sjekk at TCP-port " + port + " er åpnet i ruteren og videresendt til Centauri3D-serveren. Prøv igjen på mobildata med Wi-Fi av.")
		}
		return nil, err
	}
	var response struct{ Token string }
	if json.Unmarshal(b, &response) != nil || response.Token == "" {
		return nil, errors.New("Serveren returnerte ingen paring")
	}
	return &Pairing{Address: address, Fingerprint: i.Fingerprint, Token: response.Token}, nil
}
