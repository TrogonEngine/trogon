package launch

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/graphics/render"
)

// PlayerFlags provides the same launch settings to a game and Studio's
// headless configuration report. The host supplies facts about its device.
type PlayerFlags struct {
	Overrides Overrides
	Profiles  string
	Device    Device
	Detect    bool
}

func (f *PlayerFlags) Register(fs *flag.FlagSet) {
	fs.Func("set", "override player page/field=value (repeatable)", f.Overrides.Set)
	fs.StringVar(&f.Profiles, "device-profiles", "", "JSON file with device matching rules")
	fs.BoolVar(&f.Detect, "detect-device", false, "probe the native graphics adapter for -device-profiles")
	fs.StringVar(&f.Device.Kind, "device-kind", "", "device class for -device-profiles")
	fs.Uint64Var(&f.Device.VRAMMiB, "vram-mib", 0, "device memory in MiB for -device-profiles (0 means unknown)")
}

func (f PlayerFlags) Specified() bool {
	return f.Overrides.Values != nil || f.Profiles != "" || f.Device != (Device{}) || f.Detect
}

// Resolve computes the allocation policy and its explanation in one pass.
func (f PlayerFlags) Resolve(s project.Settings, target string) (render.Config, DeviceReport, error) {
	var probe func() (Device, error)
	if f.Detect {
		if f.Profiles == "" || f.Device != (Device{}) || target != runtime.GOOS {
			return render.Config{}, DeviceReport{}, fmt.Errorf("-detect-device requires -device-profiles, the host OS and no simulated device values")
		}
		probe = ProbeDevice
	}
	if f.Profiles != "" {
		data, err := os.ReadFile(f.Profiles)
		if err != nil {
			return render.Config{}, DeviceReport{}, err
		}
		_, cfg, report, err := deviceConfigFor(s, target, f.Overrides.Values, data, f.Device, probe)
		return cfg, report, err
	}
	if f.Device != (Device{}) {
		return render.Config{}, DeviceReport{}, fmt.Errorf("-device-kind and -vram-mib require -device-profiles")
	}
	cfg, report, err := resolveReport(s, target, f.Overrides.Values)
	return cfg, DeviceReport{Report: report}, err
}
