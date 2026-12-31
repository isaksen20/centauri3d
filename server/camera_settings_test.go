package main

import (
	"testing"

	"centauri3d/bridge"
)

func TestCameraSettingsShortcutTargetsTheCameraHost(t *testing.T) {
	for _, tc := range []struct {
		kind, address string
		local         bool
		want          string
	}{
		{"marlin", "http://127.0.0.1:5000", true, "/admin/camera"},
		{"marlin", "http://127.0.0.1:5000", false, ""},
		{"marlin", "https://192.168.1.148:8555", false, "https://192.168.1.148:8554/admin/camera"},
		{"marlin", "https://198.51.100.1:8555", false, ""},
		{"cc1", "http://192.168.1.110", true, ""},
	} {
		if got := cameraSettingsLink(bridge.Device{Kind: tc.kind, Address: tc.address}, tc.local); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.kind, tc.address, got, tc.want)
		}
	}
}
