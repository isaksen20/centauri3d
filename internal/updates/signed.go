package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

//go:embed release-key.pem
var releaseKeyPEM []byte

const maxManifest = 32 << 10
const maxEnvelope = 48 << 10

type envelope struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
}

// SignedServerRelease reads the manifest published alongside an exact stable server version.
func SignedServerRelease(ctx context.Context, component, version string) (Asset, []byte, error) {
	base, _, ok := strings.Cut(version, "-")
	if !ok || !versionPattern.MatchString(version) {
		return Asset{}, nil, errors.New("Den installerte versjonen har ikke en publisert stabil pakke")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/releases/download/v"+base+"/release-signed.json", nil)
	if err != nil {
		return Asset{}, nil, err
	}
	res, err := releaseClient(12 * time.Second).Do(req)
	if err != nil {
		return Asset{}, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Asset{}, nil, errors.New("GitHub har ikke en signert liste for den installerte versjonen")
	}
	signed, err := io.ReadAll(io.LimitReader(res.Body, maxEnvelope+1))
	if err != nil {
		return Asset{}, nil, err
	}
	checker := ServerChecker()
	release, err := checker.CheckSaved(signed, component, version)
	if err != nil || release.Latest.Version != version {
		return Asset{}, nil, errors.New("Den signerte listen samsvarer ikke med den installerte versjonen")
	}
	return release.Latest, signed, nil
}

func ServerChecker() Checker {
	block, _ := pem.Decode(releaseKeyPEM)
	if block == nil {
		panic("invalid embedded update public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok {
		panic("invalid embedded update public key")
	}
	return Checker{key: key}
}

func verifyEnvelope(data []byte, key ed25519.PublicKey) (Manifest, error) {
	var m Manifest
	var signed envelope
	if len(key) != ed25519.PublicKeySize || len(data) > maxEnvelope || json.Unmarshal(data, &signed) != nil ||
		len(signed.Manifest) > maxManifest || !ed25519.Verify(key, signed.Manifest, signed.Signature) {
		return m, errors.New("Oppdateringslisten har ugyldig signatur")
	}
	if json.Unmarshal(signed.Manifest, &m) != nil || !m.valid() {
		return m, errors.New("Den signerte oppdateringslisten er ugyldig")
	}
	return m, nil
}

// CheckSigned returns the validated release metadata and its signed envelope.
func (c *Checker) CheckSigned(ctx context.Context, component, installed string) (Status, []byte, error) {
	c.Lock()
	defer c.Unlock()
	status, err := c.checkLocked(ctx, component, installed, false)
	if err != nil {
		return status, nil, err
	}
	if len(c.signed) == 0 {
		return Status{}, nil, errors.New("Oppdateringslisten mangler signatur")
	}
	return status, c.signed, nil
}

func (c *Checker) CheckSaved(data []byte, component, installed string) (Status, error) {
	manifest, err := verifyEnvelope(data, c.key)
	if err != nil {
		return Status{}, err
	}
	return manifest.Check(component, installed)
}

// VerifyServerPackage verifies a local copy against the same publisher key and
// manifest constraints used by the browser download.
func VerifyServerPackage(manifest, pkg io.Reader, component, installed string) (Status, error) {
	c := ServerChecker()
	data, err := io.ReadAll(io.LimitReader(manifest, maxEnvelope+1))
	if err != nil {
		return Status{}, err
	}
	m, err := verifyEnvelope(data, c.key)
	if err != nil {
		return Status{}, err
	}
	status, err := m.Check(component, installed)
	if err != nil {
		return status, err
	}
	return status, verifyPackage(status.Latest, pkg, io.Discard)
}
