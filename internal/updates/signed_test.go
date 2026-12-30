package updates

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
)

func TestSignedReleaseRejectsUnsignedAndChangedManifest(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const tag = "v0.3.18"
	const name = "centauri3d_0.3.18-1_arm64.deb"
	raw, err := json.Marshal(Manifest{
		Schema: 1, Repository: Repository, Tag: tag, ReleaseURL: site + "/releases/tag/" + tag,
		Components: map[string]Asset{"server_arm64": {
			Version: "0.3.18-1", File: name, URL: site + "/releases/download/" + tag + "/" + name,
			Size: 1, SHA256: strings.Repeat("0", 64),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(key, raw)
	signed, _ := json.Marshal(envelope{Manifest: raw, Signature: signature})
	m, err := verifyEnvelope(signed, pub)
	if err != nil {
		t.Fatal(err)
	}
	status, err := m.Check("server_arm64", "0.3.18~test1-99")
	if err != nil || !status.Available {
		t.Fatalf("stable should upgrade a test build: %+v, %v", status, err)
	}
	status, err = m.Check("server_arm64", "0.3.19~test1-1")
	if err != nil || status.Available {
		t.Fatalf("older stable release should not downgrade a test build: %+v, %v", status, err)
	}
	unsigned := raw
	changed, _ := json.Marshal(envelope{Manifest: append(raw, '\n'), Signature: signature})
	for _, input := range [][]byte{unsigned, changed} {
		if _, err := verifyEnvelope(input, pub); err == nil {
			t.Fatal("accepted manifest with missing or mismatched signature")
		}
	}
}
