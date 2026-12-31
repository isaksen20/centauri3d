package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"path/filepath"
	"testing"
)

func TestCustomPanelHTTPSDoesNotChangeAppCertificate(t *testing.T) {
	dir := t.TempDir()
	if err := initTLS(dir); err != nil {
		t.Fatal(err)
	}
	before, err := serverFingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	base, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		t.Fatal(err)
	}
	const host = "verksted.local"
	alias, err := panelCertificate(dir, host, base)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a := &app{directory: dir, configuredPanelHost: host}
	if !a.serveAdmin(ctx, "127.0.0.1:0") {
		t.Fatal("HTTPS panel did not start")
	}
	check := func(name string, trusted *x509.Certificate, fingerprint string) {
		t.Helper()
		roots := x509.NewCertPool()
		roots.AddCert(trusted)
		conn, err := tls.Dial("tcp", net.JoinHostPort("127.0.0.1", a.panelPort),
			&tls.Config{ServerName: name, RootCAs: roots, MinVersion: tls.VersionTLS13})
		if err != nil {
			t.Fatalf("HTTPS handshake for %s: %v", name, err)
		}
		defer conn.Close()
		peer := conn.ConnectionState().PeerCertificates[0]
		if !peer.Equal(trusted) || fingerprint == "" {
			t.Fatalf("wrong certificate for %s", name)
		}
	}
	check(host, alias.Leaf, a.panelFingerprint)
	check("localhost", base.Leaf, before)
	if after, err := serverFingerprint(dir); err != nil || after != before {
		t.Fatalf("app fingerprint changed: %q, %v", after, err)
	}
}

func TestCustomAPIPortAndFallback(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(probe.Addr().String())
	fallback, active, notice, err := openAPIListener("127.0.0.1:0", port)
	probe.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer fallback.Close()
	if active == port || notice == "" {
		t.Fatalf("expected a fallback port, got %s (%s)", active, notice)
	}
	custom, active, notice, err := openAPIListener("127.0.0.1:0", port)
	if err != nil {
		t.Fatal(err)
	}
	defer custom.Close()
	if active != port || notice != "" {
		t.Fatalf("expected a custom port, got %s (%s)", active, notice)
	}
}
