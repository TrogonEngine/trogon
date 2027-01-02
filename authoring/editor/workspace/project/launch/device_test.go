package launch_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

func TestDeviceProfiles(t *testing.T) {
	const root = "../../../examples/module-settings"
	data, err := os.ReadFile(root + "/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := project.ReadProfile(root, "Compact")
	if err != nil {
		t.Fatal(err)
	}
	f.Values.Platforms = map[string]module.Values{"linux": {"render.memory": json.RawMessage(`{"ceiling_mib":64,"bucket_px":16}`)}}
	for _, tc := range []struct {
		kind            string
		mib             uint64
		profile, source string
		budget          uint64
	}{
		{"desktop", 1025, "desktop", "Device desktop", 128},
		{"desktop", 0, "desktop", "Device desktop", 128},
		{"desktop", 1024, "constrained", "Device safe", 16},
		{"constrained", 0, "constrained", "Device safe", 16},
		{"unknown", 512, "safe", "Device safe", 16},
	} {
		_, cfg, r, err := launch.DeviceConfigFor(f.Values, "linux", nil, data, launch.Device{Kind: tc.kind, VRAMMiB: tc.mib})
		if err != nil {
			t.Fatal(err)
		}
		if r.DeviceProfile != tc.profile || r.Fields["render.memory/ceiling_mib"].Source != tc.source ||
			cfg.VRAMBudget != tc.budget<<20 || r.Budget != cfg.VRAMBudget || cfg.TargetBucket != 16 ||
			cfg.NoBackgroundPrewarm != (tc.profile == "constrained") ||
			strings.Contains(r.DeviceReason, "fallback") != (tc.profile == "safe") {
			t.Fatal(tc, cfg, r)
		}
	}
	overrides := module.Values{"render.memory": json.RawMessage(`{"ceiling_mib":32}`)}
	_, cfg, r, err := launch.DeviceConfigFor(f.Values, "linux", overrides, data, launch.Device{Kind: "desktop"})
	if err != nil || cfg.VRAMBudget != 32<<20 || r.Fields["render.memory/ceiling_mib"].Source != "Launch" {
		t.Fatal(cfg, r, err)
	}
	if _, cfg, err := launch.ConfigFor(f.Values, "linux", nil); err != nil || cfg.VRAMBudget != 64<<20 {
		t.Fatal("device settings escaped launch", cfg, err)
	}
}

func TestDeviceMatchRequiresAllCriteria(t *testing.T) {
	data := []byte(`{"fallback":"base","profiles":[{"name":"base"},{"name":"high","match":[{"target":"linux","kind":"desktop","min_vram_mib":4096}]}]}`)
	for _, tc := range []struct {
		target, kind string
		mib          uint64
		want         string
	}{
		{"linux", "desktop", 4096, "high"},
		{"linux", "desktop", 4095, "base"},
		{"linux", "unknown", 4096, "base"},
		{"windows", "desktop", 4096, "base"},
	} {
		_, _, r, err := launch.DeviceConfigFor(project.DefaultSettings(), tc.target, nil, data, launch.Device{Kind: tc.kind, VRAMMiB: tc.mib})
		if err != nil || r.DeviceProfile != tc.want {
			t.Fatal(tc, r, err)
		}
	}
}

func TestDeviceRejectsInvalidCatalog(t *testing.T) {
	for _, tc := range []struct{ profile, want string }{
		{`{"name":"a","extends":"b"},{"name":"b","extends":"a"}`, "cycle"},
		{`{"name":"a","extends":"a"}`, "cycle"},
		{`{"name":"a","extends":"missing"}`, "parent"},
		{`{"name":"base"}`, "duplicate"},
		{`{"name":"a","match":[{}]}`, "invalid match"},
		{`{"name":"a","match":[{"kind":"desktop","min_vram_mib":0}]}`, "invalid match"},
		{`{"name":"a","match":[{"kind":"desktop","max_vram_mib":0}]}`, "invalid match"},
		{`{"name":"a","match":[{"min_vram_mib":16,"max_vram_mib":8}]}`, "invalid match"},
		{`{"name":"a","match":[{"typo":"desktop"}]}`, "unknown"},
		{`{"name":"a","match":[{"kind":"desktop","kind":"constrained"}]}`, "duplicate"},
		{`{"name":"a","modules":{"render.memory":{"frames":99}}}`, "invalid value"},
	} {
		data := []byte(`{"fallback":"base","profiles":[{"name":"base"},` + tc.profile + `]}`)
		if _, _, _, err := launch.DeviceConfigFor(project.DefaultSettings(), "linux", nil, data, launch.Device{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc, err)
		}
	}
}

func TestDeviceRequiresKnownFallback(t *testing.T) {
	for _, data := range []string{
		`{"profiles":[{"name":"base"}]}`,
		`{"fallback":"unknown","profiles":[{"name":"base"}]}`,
	} {
		_, _, _, err := launch.DeviceConfigFor(project.DefaultSettings(), "linux", nil, []byte(data), launch.Device{})
		if err == nil || !strings.Contains(err.Error(), "unknown device fallback") {
			t.Fatal(data, err)
		}
	}
}

func TestEmptyDeviceReportOmitsDeviceFields(t *testing.T) {
	got, err := json.Marshal(launch.DeviceReport{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(launch.Report{})
	if err != nil || string(got) != string(want) {
		t.Fatal(string(got), string(want), err)
	}
}
