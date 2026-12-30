package main

import "testing"

func TestVerifyUpdatePlanOnlyAllowsExpectedPackage(t *testing.T) {
	const valid = "Inst centauri3d [0.3.22-1] (0.3.23-1 local-deb [amd64])\nConf centauri3d (0.3.23-1 local-deb [amd64])\n"
	for _, test := range []struct {
		plan string
		ok   bool
	}{
		{valid, true},
		{valid + "Inst avahi-daemon (1.0 local [amd64])", false},
		{valid + "Conf a-pending-package (1.0 local [amd64])", false},
		{valid + "Remv unrelated [1.0]", false},
		{"Inst centauri3d (0.3.23-2 local-deb [amd64])", false},
		{"0 upgraded, 0 newly installed, 0 to remove", false},
	} {
		if err := verifyUpdatePlan(test.plan, "0.3.23-1", "amd64"); (err == nil) != test.ok {
			t.Fatalf("unexpected result for %q: %v", test.plan, err)
		}
	}
}
