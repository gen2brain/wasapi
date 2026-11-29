package wasapi

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestDevices(t *testing.T) {
	out, err := exec.Command("powershell", "-NoProfile", "-Command",
		"Get-PnpDevice -Class AudioEndpoint -Status OK | ForEach-Object { $_.FriendlyName }").Output()
	if err != nil {
		t.Skipf("powershell: %v", err)
	}

	var want []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			want = append(want, l)
		}
	}

	var got []string

	for _, flow := range []Flow{Render, Capture} {
		devs, err := Devices(flow, StateActive)
		if err != nil {
			t.Fatal(err)
		}

		for _, d := range devs {
			if d.ID == "" || d.Name == "" || d.State != StateActive || d.Flow != flow {
				t.Errorf("bad device %+v", d)
			}

			got = append(got, d.Name)
		}

		if len(devs) == 0 {
			continue
		}

		def, err := DefaultDevice(flow, Console)
		if err != nil {
			t.Fatal(err)
		}

		if !slices.ContainsFunc(devs, func(d Device) bool { return d.ID == def.ID }) {
			t.Errorf("default %s %q not among the active devices", flow, def.Name)
		}
	}

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("active endpoints %q, PowerShell %q", got, want)
	}
}
