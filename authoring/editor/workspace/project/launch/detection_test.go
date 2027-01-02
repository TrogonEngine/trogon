package launch

import (
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestProbeSelectionAndFailure(t *testing.T) {
	catalog := []byte(`{"fallback":"safe","profiles":[
		{"name":"safe","modules":{"audio.mixer":{"voices":4}}},
		{"name":"fast","match":[{"kind":"discrete-gpu","min_vram_mib":2048}]},
		{"name":"platform","match":[{"target":"linux"}]}
	]}`)
	for _, tc := range []struct {
		device  Device
		err     error
		profile string
	}{
		{Device{Kind: "discrete-gpu", VRAMMiB: 2048}, nil, "fast"},
		{Device{Kind: "integrated-gpu"}, nil, "platform"},
		{Device{}, errors.New("private driver path"), "safe"},
	} {
		calls := 0
		probe := func() (Device, error) { calls++; return tc.device, tc.err }
		_, _, r, err := deviceConfigFor(project.DefaultSettings(), "linux", nil, catalog, Device{}, probe)
		if err != nil || calls != 1 || r.DeviceProfile != tc.profile || r.Detection == nil ||
			r.Detection.Available != (tc.err == nil) || r.Detection.Kind != tc.device.Kind || r.Detection.BudgetMiB != tc.device.VRAMMiB {
			t.Fatal(tc, r, err)
		}
		if tc.err != nil {
			data, err := json.Marshal(r)
			if err != nil || strings.Contains(string(data), "private") || r.Audio.Voices != 4 ||
				!strings.Contains(r.DeviceReason, "unavailable") {
				t.Fatal(string(data), err)
			}
		}
	}
}

func TestDetectRequiresHostAndCatalog(t *testing.T) {
	for _, f := range []PlayerFlags{
		{Detect: true},
		{Detect: true, Profiles: "devices.json", Device: Device{Kind: "desktop"}},
		{Detect: true, Profiles: "devices.json", Device: Device{VRAMMiB: 512}},
	} {
		if _, _, err := f.Resolve(project.DefaultSettings(), runtime.GOOS); !f.Specified() || err == nil || !strings.Contains(err.Error(), "-detect-device") {
			t.Fatal(f, err)
		}
	}
	f := PlayerFlags{Detect: true, Profiles: "devices.json"}
	if _, _, err := f.Resolve(project.DefaultSettings(), "anotheros"); err == nil || !strings.Contains(err.Error(), "host OS") {
		t.Fatal(err)
	}
}
