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
)

//go:embed release-key.pem
var releaseKeyPEM []byte

const maxManifest = 32 << 10
const maxEnvelope = 48 << 10

type envelope struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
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
