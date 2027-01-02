package main

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
)

type audioRule struct {
	Target    *float64 `json:"target_lufs"`
	Tolerance *float64 `json:"tolerance_lu"`
}

type profile struct {
	Target   string               `json:"target"`
	Warnings string               `json:"warnings"`
	FailOn   []string             `json:"fail_on"`
	Audio    map[string]audioRule `json:"audio"`
}

func validBus(bus string) bool {
	switch bus {
	case "music", "voice", "sfx", "ui":
		return true
	}
	return false
}

func validLevel(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func loadProfile(path, target string) (profile, error) {
	p := profile{Warnings: "error"}
	if path == "" {
		p.Target = target
		return p, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return p, err
	}
	if len(data) > limit {
		return p, errors.New("delivery profile exceeds 64 KiB")
	}
	if err := jsonv2.Unmarshal(data, &p, jsonv2.RejectUnknownMembers(true)); err != nil {
		return p, fmt.Errorf("delivery profile: %w", err)
	}
	if p.Target == "" || strings.TrimSpace(p.Target) != p.Target || target != "" && target != p.Target {
		return p, errors.New("profile needs a target matching -target")
	}
	if p.Warnings != "error" && p.Warnings != "report" {
		return p, errors.New("warnings must be error or report")
	}
	for _, code := range p.FailOn {
		switch code {
		case bake.OptionalExtension, bake.MaterialExtension, bake.GLTFLoss, bake.TextureSettingsWarning, bake.ImporterWarning:
		default:
			return p, fmt.Errorf("unknown warning code %q", code)
		}
	}
	for bus, rule := range p.Audio {
		if !validBus(bus) || rule.Target == nil || rule.Tolerance == nil || !validLevel(*rule.Target) || !validLevel(*rule.Tolerance) || *rule.Tolerance < 0 {
			return p, fmt.Errorf("invalid audio rule for %q: select a valid bus, target_lufs and nonnegative tolerance_lu", bus)
		}
	}
	return p, nil
}

type pakReport struct {
	Target      string            `json:"target"`
	Sources     []string          `json:"sources,omitempty"`
	Published   bool              `json:"published"`
	Diagnostics []bake.Diagnostic `json:"diagnostics"`
	Error       string            `json:"error,omitempty"`
}

// Apply delivery policy after loading diagnostics, so changing severity
// works immediately even for a warm cache. Errors cannot be demoted.
func (p profile) evaluate(rows []bake.Diagnostic) error {
	var failures []error
	for i := range rows {
		d := &rows[i]
		if p.Warnings == "error" || slices.Contains(p.FailOn, d.Code) {
			d.Severity = "error"
		}
		if d.Severity == "error" {
			failures = append(failures, fmt.Errorf("%s [%s] %s: %s %s", d.Path, d.Code, d.Element, d.Reason, d.Action))
		}
	}
	return errors.Join(failures...)
}

func (r pakReport) write(out io.Writer, err error) error {
	r.Published = err == nil
	if err != nil {
		r.Error = err.Error()
	}
	return errors.Join(err, json.NewEncoder(out).Encode(r))
}
