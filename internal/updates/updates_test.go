package updates

import (
	"strings"
	"testing"
)

func TestUpdateSelectsDebianRevisionAndRejectsOtherOrigins(t *testing.T) {
	const name = "centauri3d_0.3.10-2_arm64.deb"
	manifest := Manifest{Schema: 1, Repository: Repository, Tag: "v0.3.10", ReleaseURL: site + "/releases/tag/v0.3.10",
		Components: map[string]Asset{"server_arm64": {
			Version: "0.3.10-2", File: name, URL: site + "/releases/download/v0.3.10/" + name, Size: 123, SHA256: strings.Repeat("A", 64),
		}},
	}
	for _, test := range []struct {
		installed string
		available bool
	}{{"0.3.9-8", true}, {"0.3.10-1", true}, {"0.3.10-2", false}, {"0.3.10-3", false}, {"0.4.0-1", false}} {
		status, err := manifest.Check("server_arm64", test.installed)
		if err != nil || status.Available != test.available {
			t.Fatalf("%s: got %t, %v", test.installed, status.Available, err)
		}
	}
	asset := manifest.Components["server_arm64"]
	asset.URL = "https://example.com/" + name
	manifest.Components["server_arm64"] = asset
	if _, err := manifest.Check("server_arm64", "0.3.9-1"); err == nil {
		t.Fatal("an update from an unrelated domain was accepted")
	}
}
