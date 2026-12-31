package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"centauri3d/internal/lanpair"
)

type octoSlicerTLS struct {
	sync.Mutex
	ca    *x509.Certificate
	key   *ecdsa.PrivateKey
	certs map[string]*tls.Certificate
}

func (s *octoSlicerTLS) load(dir string) error {
	if s.ca != nil {
		return nil
	}
	path := filepath.Join(dir, "octoprint-slicer-ca.json")
	var stored struct{ Certificate, Key []byte }
	err := readJSONFile(path, &stored)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if os.IsNotExist(err) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		stored.Key, err = x509.MarshalECPrivateKey(key)
		if err != nil {
			return err
		}
		template, err := slicerCertTemplate("Centauri3D OctoPrint API CA", time.Now().AddDate(10, 0, 0))
		if err != nil {
			return err
		}
		template.IsCA = true
		template.BasicConstraintsValid = true
		template.MaxPathLenZero = true
		template.KeyUsage = x509.KeyUsageCertSign
		stored.Certificate, err = x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			return err
		}
		if err := writeJSONFile(path, stored); err != nil {
			return err
		}
	}
	ca, err := x509.ParseCertificate(stored.Certificate)
	if err != nil {
		return err
	}
	key, err := x509.ParseECPrivateKey(stored.Key)
	if err != nil {
		return err
	}
	s.key, s.ca = key, ca
	s.certs = make(map[string]*tls.Certificate)
	return nil
}

func slicerCertTemplate(name string, expires time.Time) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	return &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: expires}, nil
}

func (s *octoSlicerTLS) authority(dir string) (string, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.load(dir); err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.ca.Raw})), nil
}

func (s *octoSlicerTLS) certificate(dir string, ip net.IP) (*tls.Certificate, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.load(dir); err != nil {
		return nil, err
	}
	if cached := s.certs[ip.String()]; cached != nil && time.Until(cached.Leaf.NotAfter) > 24*time.Hour {
		return cached, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	expiry := time.Now().AddDate(0, 3, 0)
	if s.ca.NotAfter.Before(expiry) {
		expiry = s.ca.NotAfter
	}
	template, err := slicerCertTemplate("Centauri3D OctoPrint API", expiry)
	if err != nil {
		return nil, err
	}
	template.IPAddresses = []net.IP{ip}
	template.KeyUsage = x509.KeyUsageDigitalSignature
	template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	der, err := x509.CreateCertificate(rand.Reader, template, s.ca, &key.PublicKey, s.key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	s.certs[ip.String()] = cert
	return cert, nil
}

func (a *app) serveOctoSlicer(ctx context.Context, host string, proxy http.Handler) {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, octoSlicerPort))
	if err != nil {
		log.Printf("OctoPrint API for slicere kan ikke lytte: %v", err)
		return
	}
	a.octoSlicerListening.Store(true)
	srv := &http.Server{
		Handler: a.octoSlicerProxy(proxy), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 8 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			ip := ipFromAddr(hello.Conn.LocalAddr().String())
			if a.setupPending() || !a.usbConfig().octoSlicerKeyActive() ||
				!slicerLocalPeer(hello.Conn.RemoteAddr().String()) || (!lanpair.Private(ip) && !ip.IsLoopback()) {
				return nil, errors.New("OctoPrint API er bare tilgjengelig på lokalnettet")
			}
			return a.octoSlicerTLS.certificate(a.directory, ip)
		}},
	}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	go func() {
		defer a.octoSlicerListening.Store(false)
		if err := srv.ServeTLS(listener, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("OctoPrint API for slicere stoppet: %v", err)
		}
	}()
}
