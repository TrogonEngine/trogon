package studio

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core"
)

// A preset replaces one explicitly named group in the open setup. It never
// chooses a destination project, profile or file on behalf of the user.
type preset struct {
	Scope  string          `json:"scope"`
	Target string          `json:"target,omitempty"`
	Values json.RawMessage `json:"values"`
}

type startupPreset struct {
	GameScene string          `json:"game_scene,omitempty"`
	Startup   project.Startup `json:"startup"`
}

type presetScope struct {
	id, label string
}

func (d *projectDraft) presetScopes() []presetScope {
	scopes := []presetScope{
		{"rendering", "Rendering"}, {"window", "Player window"}, {"startup", "Maps & startup"},
		{"preview", "3D preview"}, {"studio", "Studio overrides"},
	}
	for _, page := range d.modules {
		label := page.Label
		if d.platform != "" {
			label += " · " + targetLabel(d.platform)
		}
		scopes = append(scopes, presetScope{"module/" + page.ID, label})
	}
	return scopes
}

func (d *projectDraft) pageFor(scope string) (module.Page, error) {
	for _, p := range d.modules {
		if scope == "module/"+p.ID {
			return p, nil
		}
	}
	return module.Page{}, fmt.Errorf("unavailable preset scope %q", scope)
}

// Do not export private or unknown provider data. Preserve the difference
// between an explicit default and an omitted (inherited) value.
func (d *projectDraft) encodePreset(scope string) ([]byte, error) {
	s := d.values
	out := preset{Scope: scope}
	var values any
	switch scope {
	case "window":
		values = s.Window
	case "rendering":
		values = s.Rendering
	case "startup":
		values = startupPreset{s.GameScene, s.Startup}
	case "preview":
		values = s.Preview
	case "studio":
		if _, err := resolveStudio(DefaultSettings(), s); err != nil {
			return nil, err
		}
		values = s.Studio
		if s.Studio == nil {
			values = map[string]json.RawMessage{}
		}
	default:
		p, err := d.pageFor(scope)
		if err != nil {
			return nil, err
		}
		out.Target = d.platform
		layers := s.ModuleLayers(out.Target, nil)
		layer := layers[len(layers)-1]
		fields, err := p.Resolve(layer)
		if err != nil {
			return nil, err
		}
		data := map[string]any{}
		for k, v := range fields {
			if v.Source == layer.Source {
				data[k] = v.Value
			}
		}
		values = data
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	out.Values = raw
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(data) >= maxPresetBytes {
		return nil, errors.New("preset exceeds 64 KiB")
	}
	return append(data, '\n'), nil
}

func parsePreset(data []byte) (preset, error) {
	var in preset
	if len(data) > maxPresetBytes {
		return in, errors.New("preset exceeds 64 KiB")
	}
	// Reject duplicate keys, invalid UTF-8, ambiguous nulls and unknown
	// members rather than converting them to zero values or silent resets.
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return in, err
		}
		if tok.Kind() == 'n' {
			return in, errors.New("omit inherited values instead of using null")
		}
	}
	if err := jsonv2.Unmarshal(data, &in, jsonv2.RejectUnknownMembers(true)); err != nil {
		return in, err
	}
	if len(in.Values) == 0 || in.Values[0] != '{' {
		return in, errors.New("expected preset values object")
	}
	if in.Target != "" && !strings.HasPrefix(in.Scope, "module/") {
		return in, errors.New("only module presets can target a platform")
	}
	return in, nil
}

// The receiver is a detached candidate. Check every supplied field before
// replacing the registered ones, leaving unknown destination keys intact.
func (d *projectDraft) importModule(in preset) error {
	p, err := d.pageFor(in.Scope)
	if err != nil {
		return err
	}
	layer := module.Layer{Source: "Preset", Values: module.Values{p.ID: in.Values}, Platform: in.Target != ""}
	fields, err := p.Resolve(layer)
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(in.Values, &raw); err != nil {
		return err
	}
	for key := range raw {
		if _, exists := fields[key]; !exists {
			return fmt.Errorf("unknown setting %s/%s", p.ID, key)
		}
	}
	for _, f := range p.Fields {
		if layer.Platform && !f.PerPlatform {
			continue
		}
		var value any
		if fields[f.ID].Source == layer.Source {
			value = fields[f.ID].Value
		}
		if err := d.setModule(p, in.Target, f.ID, value); err != nil {
			return err
		}
	}
	return nil
}

func (d *projectDraft) candidate(in preset) (project.Settings, error) {
	next := *d
	s := &next.values
	s.CloneModules()
	decode := func(v any) error { return jsonv2.Unmarshal(in.Values, v, jsonv2.RejectUnknownMembers(true)) }
	var err error
	switch in.Scope {
	case "window":
		s.Window = project.DefaultSettings().Window
		err = decode(&s.Window)
	case "rendering":
		s.Rendering = project.DefaultSettings().Rendering
		err = decode(&s.Rendering)
	case "startup":
		var v startupPreset
		err = decode(&v)
		s.GameScene, s.Startup = v.GameScene, v.Startup
	case "preview":
		s.Preview = project.PreviewSettings{}
		err = decode(&s.Preview)
	case "studio":
		s.Studio = nil
		err = decode(&s.Studio)
	default:
		err = next.importModule(in)
	}
	return *s, err
}

func (e *studio) checkPreset(s project.Settings) error {
	if _, err := resolveStudio(e.personal(), s); err != nil {
		return err
	}
	return e.draft.checkSetup(e.root, s)
}

// Only single filenames are accepted. Restrict names to portable characters
// so a preset can be copied between Studio installations.
func presetFilename(name string) (string, error) {
	if name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > 48 || !filepath.IsLocal(name) ||
		strings.IndexFunc(name, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" -_", r)
		}) >= 0 {
		return "", errors.New("use 1–48 letters, numbers, spaces, hyphens or underscores")
	}
	return name + ".json", nil
}

func (e *studio) presetFolder() string { return filepath.Join(e.userDir, "presets") }

func (e *studio) presetFiles(dir string) ([]string, error) {
	if e.userDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if _, err := presetFilename(name); ok && err == nil && entry.Type().IsRegular() {
			names = append(names, name)
		}
	}
	return names, nil
}

func (e *studio) readPreset(dir, name string) ([]byte, error) {
	if e.userDir == "" {
		return nil, errors.New("no user settings directory")
	}
	file, err := presetFilename(name)
	if err != nil {
		return nil, err
	}
	return readPersonalFile(filepath.Join(dir, file))
}

func (e *studio) writePreset(dir, name string, data []byte) error {
	if e.userDir == "" {
		return errors.New("no user settings directory")
	}
	file, err := presetFilename(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, file)
	return core.WriteFileAtomicChecked(path, data, func() error {
		_, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil {
			return errors.New("preset already exists. Choose another name")
		}
		return err
	})
}
