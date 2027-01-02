package launch

import (
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// Device contains host-supplied facts. Zero VRAM means unknown and never
// satisfies a memory bound, even one specifying only a maximum.
type Device struct {
	Kind    string
	VRAMMiB uint64
}

// DeviceReport explains the selected tier alongside the effective settings.
type DeviceReport struct {
	Report
	DeviceProfile string     `json:"device_profile,omitempty"`
	DeviceReason  string     `json:"device_reason,omitempty"`
	Detection     *Detection `json:"detection,omitempty"`
}

// Detection reports only the information used for profile matching.
type Detection struct {
	Available bool   `json:"available"`
	Kind      string `json:"kind,omitempty"`
	BudgetMiB uint64 `json:"budget_mib,omitempty"`
}

type deviceFile struct {
	Fallback string          `json:"fallback"`
	Profiles []deviceProfile `json:"profiles"`
}

type deviceProfile struct {
	Name    string        `json:"name"`
	Extends string        `json:"extends"`
	Match   []deviceMatch `json:"match"`
	Modules module.Values `json:"modules"`
}

type deviceMatch struct {
	Target string  `json:"target"`
	Kind   string  `json:"kind"`
	Min    *uint64 `json:"min_vram_mib"`
	Max    *uint64 `json:"max_vram_mib"`
}

func (m deviceMatch) valid() bool {
	return m != (deviceMatch{}) &&
		(m.Target == "" || project.ValidTarget(m.Target)) &&
		(m.Kind == "" || identifier.MatchString(m.Kind)) &&
		(m.Min == nil || *m.Min > 0) &&
		(m.Max == nil || *m.Max > 0) &&
		(m.Min == nil || m.Max == nil || *m.Min <= *m.Max)
}

func (m deviceMatch) matches(target string, d Device) bool {
	return (m.Target == "" || m.Target == target) &&
		(m.Kind == "" || m.Kind == d.Kind) &&
		(m.Min == nil || d.VRAMMiB >= *m.Min) &&
		(m.Max == nil || d.VRAMMiB > 0 && d.VRAMMiB <= *m.Max)
}

func (p deviceProfile) layer() module.Layer {
	return module.Layer{Source: "Device " + p.Name, Values: p.Modules, Platform: true}
}

// Validate the entire catalog, including profiles unused on this machine.
func (f deviceFile) validate() (map[string]deviceProfile, error) {
	byName := make(map[string]deviceProfile, len(f.Profiles))
	pages := PlayerPages()
	for _, p := range f.Profiles {
		if !identifier.MatchString(p.Name) || byName[p.Name].Name != "" {
			return nil, fmt.Errorf("invalid or duplicate device profile %q", p.Name)
		}
		byName[p.Name] = p
		for _, m := range p.Match {
			if !m.valid() {
				return nil, fmt.Errorf("invalid match for device profile %q", p.Name)
			}
		}
		for _, page := range pages {
			if _, err := page.Resolve(p.layer()); err != nil {
				return nil, err
			}
		}
	}
	if _, ok := byName[f.Fallback]; !ok {
		return nil, fmt.Errorf("unknown device fallback %q", f.Fallback)
	}
	// Mark each path by its starting profile. Encountering the same mark
	// twice means a cycle. Other marks lead to already validated parents.
	visited := map[string]string{}
	for _, p := range f.Profiles {
		for name := p.Name; name != ""; name = byName[name].Extends {
			if _, ok := byName[name]; !ok {
				return nil, fmt.Errorf("unknown device parent %q", name)
			}
			if visited[name] == p.Name {
				return nil, fmt.Errorf("device profile inheritance cycle at %q", name)
			}
			if visited[name] != "" {
				break
			}
			visited[name] = p.Name
		}
	}
	return byName, nil
}

func (f deviceFile) selectProfile(target string, d Device) (string, string) {
	for _, p := range f.Profiles {
		for i, match := range p.Match {
			if match.matches(target, d) {
				return p.Name, fmt.Sprintf("matched %s rule %d on %s", p.Name, i+1, target)
			}
		}
	}
	return f.Fallback, fmt.Sprintf("no device rule matched on %s, using fallback %s", target, f.Fallback)
}

// DeviceConfigFor applies the first matching profile in JSON declaration
// order, or the required fallback. Match objects are alternatives. All
// criteria within one object must match. Only settings are inherited.
// Precedence is project, named setup, target, device ancestors, selected
// device and finally explicit launch overrides.
func DeviceConfigFor(s project.Settings, target string, transient module.Values, data []byte, device Device) (window.Config, render.Config, DeviceReport, error) {
	return deviceConfigFor(s, target, transient, data, device, nil)
}

func deviceConfigFor(s project.Settings, target string, transient module.Values, data []byte, device Device, probe func() (Device, error)) (window.Config, render.Config, DeviceReport, error) {
	if !project.ValidTarget(target) {
		return window.Config{}, render.Config{}, DeviceReport{}, fmt.Errorf("expected a target OS name")
	}
	var f deviceFile
	if err := json.Unmarshal(data, &f, json.RejectUnknownMembers(true)); err != nil {
		return window.Config{}, render.Config{}, DeviceReport{}, fmt.Errorf("device profiles: %w", err)
	}
	profiles, err := f.validate()
	if err != nil {
		return window.Config{}, render.Config{}, DeviceReport{}, err
	}
	report := DeviceReport{Report: Report{Target: target, Fields: map[string]Setting{}}}
	if probe != nil {
		detected, err := probe()
		if err != nil || detected.Kind == "" {
			report.Detection = &Detection{}
			report.DeviceProfile = f.Fallback
			report.DeviceReason = "adapter unavailable, using fallback " + f.Fallback
		} else {
			device = detected
			report.Detection = &Detection{Available: true, Kind: detected.Kind, BudgetMiB: detected.VRAMMiB}
		}
	}
	if report.DeviceProfile == "" {
		report.DeviceProfile, report.DeviceReason = f.selectProfile(target, device)
	}
	var layers []module.Layer
	for name := report.DeviceProfile; name != ""; name = profiles[name].Extends {
		layers = append(layers, profiles[name].layer())
	}
	slices.Reverse(layers)
	w, r, err := resolve(s, target, transient, &report.Report, layers...)
	if err != nil {
		return window.Config{}, render.Config{}, DeviceReport{}, err
	}
	return w, r, report, nil
}
