package launch

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/graphics/render"
)

// Report describes the settings consumed by the renderer and mixer.
// It excludes project identity, paths, preferences and opaque plugin data.
type Report struct {
	Target      string             `json:"target"`
	Fields      map[string]Setting `json:"fields"`
	Budget      uint64             `json:"effective_vram_bytes"`
	Audio       AudioConfig        `json:"audio"`
	Unsupported []string           `json:"unsupported"`
}

type Setting struct {
	Value   any    `json:"value"`
	Source  string `json:"source"`
	Enabled bool   `json:"enabled"`
}

// ReportFor resolves an in-memory draft or a saved setup without creating a
// GPU device. Budget includes the project's existing limit, even if it is
// lower than the selected module ceiling. Zero means no configured limit.
func ReportFor(s project.Settings, target string, transient module.Values) (Report, error) {
	_, report, err := resolveReport(s, target, transient)
	return report, err
}

func resolveReport(s project.Settings, target string, transient module.Values) (render.Config, Report, error) {
	if !project.ValidTarget(target) {
		return render.Config{}, Report{}, fmt.Errorf("expected a target OS name")
	}
	r := Report{Target: target, Fields: map[string]Setting{}}
	_, cfg, err := resolve(s, target, transient, &r)
	if err != nil {
		return render.Config{}, Report{}, err
	}
	return cfg, r, nil
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)

// Only disclose schema-shaped identifiers. Never serialize an unknown value.
func unsupported(pages []module.Page, layers []module.Layer) []string {
	known := map[string]map[string]bool{}
	for _, p := range pages {
		known[p.ID] = map[string]bool{}
		for _, f := range p.Fields {
			known[p.ID][f.ID] = true
		}
	}
	id := func(s string) string {
		if !identifier.MatchString(s) {
			return "<invalid>"
		}
		return s
	}
	missing := map[string]bool{}
	for _, l := range layers {
		for name, raw := range l.Values {
			if known[name] == nil {
				missing[id(name)] = true
				continue
			}
			var fields module.Values
			// Page.Resolve has already validated the object.
			_ = json.Unmarshal(raw, &fields)
			for field := range fields {
				if !known[name][field] {
					missing[name+"/"+id(field)] = true
				}
			}
		}
	}
	ids := slices.AppendSeq([]string{}, maps.Keys(missing))
	slices.Sort(ids)
	return ids
}

// Overrides accepts repeated -set page/field=value flags. Each value must
// match an option declared by a player page. Invalid flags leave it intact.
type Overrides struct {
	Values module.Values
}

func (o *Overrides) Set(arg string) error {
	key, raw, ok := strings.Cut(arg, "=")
	page, field, sep := strings.Cut(key, "/")
	if !ok || !sep {
		return fmt.Errorf("expected page/field=value")
	}
	for _, p := range PlayerPages() {
		if p.ID != page {
			continue
		}
		for _, f := range p.Fields {
			if f.ID == field {
				for _, option := range f.Options {
					if fmt.Sprint(option.Value) == raw {
						return p.Set(&o.Values, field, option.Value)
					}
				}
				return fmt.Errorf("invalid option for %s", key)
			}
		}
	}
	return fmt.Errorf("unknown player setting")
}
