package main

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var panelNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.local$`)

// The app listens on a configurable TCP port. The touch panel and node
// services keep their fixed ports.
func parseServerNetwork(port, address string) (string, string, error) {
	port = strings.TrimSpace(port)
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1024 || number > 65535 || port != strconv.Itoa(number) {
			return "", "", errors.New("App-porten må være et heltall mellom 1024 og 65535")
		}
		switch port {
		case defaultAdminPort, usbPort, "8556", octoSlicerPort:
			return "", "", errors.New("Port 8554–8557 er reservert for Centauri3Ds lokale tjenester")
		}
	}
	address = strings.ToLower(strings.TrimSpace(address))
	if address == "" {
		return port, "", nil
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(address, "#") ||
		(parsed.EscapedPath() != "" && parsed.EscapedPath() != "/") ||
		!panelNamePattern.MatchString(parsed.Hostname()) ||
		(parsed.Host != parsed.Hostname() && parsed.Host != parsed.Hostname()+":"+defaultAdminPort) {
		return "", "", errors.New("Bruk en lokal HTTPS-adresse som https://verksted.local:8554/")
	}
	return port, parsed.Hostname(), nil
}

func (a *app) saveServerNetwork(port, address string) (bool, error) {
	port, host, err := parseServerNetwork(port, address)
	if err != nil {
		return false, err
	}
	if a.apiPortFixed && port != "" && port != a.apiPort {
		return false, errors.New("App-porten er satt med -listen når serveren startes")
	}
	a.Lock()
	defer a.Unlock()
	next := a.settings
	if port == "" {
		port = defaultPort
	}
	if !a.apiPortFixed && port != a.apiPort {
		probe, err := net.Listen("tcp", net.JoinHostPort(a.apiBindHost, port))
		if err != nil {
			return false, errors.New("App-porten er utilgjengelig. Velg en annen port")
		}
		probe.Close()
	}
	if !a.apiPortFixed {
		next.APIPort = port
	}
	next.PanelHost = host
	if err := writeJSONFile(filepath.Join(a.directory, "server-settings.json"), next); err != nil {
		return false, err
	}
	a.settings = next
	return a.networkPending(next), nil
}

func (a *app) networkPending(settings adminSettings) bool {
	return (!a.apiPortFixed && settings.APIPort != "" && settings.APIPort != a.apiPort) ||
		settings.PanelHost != a.configuredPanelHost
}

func panelURL(host, port string) string {
	if host == "" {
		host = localAdminName
	}
	if port == "" {
		port = defaultAdminPort
	}
	return "https://" + net.JoinHostPort(host, port) + "/"
}

func openAPIListener(base, selectedPort string) (net.Listener, string, string, error) {
	host, basePort, err := net.SplitHostPort(base)
	if err != nil {
		return nil, "", "", err
	}
	if selectedPort != "" && selectedPort != basePort {
		listener, err := net.Listen("tcp", net.JoinHostPort(host, selectedPort))
		if err == nil {
			return listener, selectedPort, "", nil
		}
		log.Printf("App-port %s kunne ikke åpnes: %v", selectedPort, err)
	}
	listener, err := net.Listen("tcp", base)
	if err != nil {
		return nil, "", "", err
	}
	notice := ""
	if selectedPort != "" && selectedPort != basePort {
		notice = "Den valgte app-porten er opptatt eller utilgjengelig. Serveren bruker standardporten."
	}
	return listener, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port), notice, nil
}

// Use a separate certificate for the configured web name. Existing app and USB
// pins still refer to tls.crt. Localhost keeps that certificate for the kiosk.
func panelCertificate(dir, host string, base tls.Certificate) (*tls.Certificate, error) {
	path := filepath.Join(dir, "panel-certificate.json")
	var der []byte
	if err := readJSONFile(path, &der); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	key, ok := base.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || base.Leaf == nil {
		return nil, errors.New("ugyldig Centauri3D-sertifikat")
	}
	if saved, err := x509.ParseCertificate(der); err == nil && saved.VerifyHostname(host) == nil {
		savedKey, ok := saved.PublicKey.(*ecdsa.PublicKey)
		if ok && savedKey.Equal(&key.PublicKey) && saved.NotAfter.Equal(base.Leaf.NotAfter) &&
			saved.CheckSignature(saved.SignatureAlgorithm, saved.RawTBSCertificate, saved.Signature) == nil {
			return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: saved}, nil
		}
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	cert := *base.Leaf
	cert.SerialNumber = serial
	cert.DNSNames = []string{host}
	cert.IPAddresses = nil
	der, err = x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	if err := writeJSONFile(path, der); err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, nil
}
