package main

import "testing"

func TestAPTUpgradeTarget(t *testing.T) {
	const install = "Inst centauri3d [0.3.43-1] (0.3.44-1 Centauri3D:centauri3d-trixie [amd64])\nConf centauri3d (0.3.44-1 Centauri3D:centauri3d-trixie [amd64])"
	for _, test := range []struct {
		name, output, version string
		reject                bool
	}{
		{name: "current", output: "0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded."},
		{name: "new release", output: install, version: "0.3.44-1"},
		{name: "another package", output: install + "\nInst avahi-daemon [0.8-14] (0.8-16 Debian [amd64])", reject: true},
		{name: "removal", output: install + "\nRemv avahi-daemon [0.8-16]", reject: true},
		{name: "pending configuration", output: "Conf centauri3d (0.3.44-1)", reject: true},
		{name: "unrecognized version", output: "Inst centauri3d (0.3.44~test Debian [amd64])", reject: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			version, err := aptUpgradeTarget(test.output, "amd64")
			if (err != nil) != test.reject || (err == nil && version != test.version) {
				t.Fatalf("aptUpgradeTarget() = %q, %v", version, err)
			}
		})
	}
}
