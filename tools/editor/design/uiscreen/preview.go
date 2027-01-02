package uiscreen

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

const maxPreviewBytes = 64 << 10

type previewData struct {
	Numbers map[string]float64 `json:"numbers"`
	Text    map[string]string  `json:"text"`
	Flags   map[string]bool    `json:"flags"`
	Actions []string           `json:"actions"`
	Player  *previewPlayer     `json:"player"`
}

type previewPlayer struct {
	Health int `json:"health"`
	Items  []struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
		Heal  int    `json:"heal"`
	} `json:"items"`
}

// PlayData loads fresh signals for one play session. With no adjacent
// preview file, retain the designer's placeholders. Never invoke game code.
func (s *Session) PlayData(record func(string)) (screen.Data, bool, error) {
	return s.PlayDataOf(s.name, record)
}

// PlayDataOf is PlayData for another screen file of the project.
func (s *Session) PlayDataOf(file string, record func(string)) (screen.Data, bool, error) {
	o := s.Options()
	name := strings.TrimSuffix(file, screen.Ext) + ".preview.json"
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return screen.Data{}, false, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return o.Data, false, nil
	}
	if err != nil {
		return screen.Data{}, false, err
	}
	if !info.Mode().IsRegular() {
		return screen.Data{}, false, fmt.Errorf("%s must be a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return screen.Data{}, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
	if err != nil {
		return screen.Data{}, false, err
	}
	data, err := parsePreview(b, record)
	if err != nil {
		return screen.Data{}, false, fmt.Errorf("%s: %w", name, err)
	}
	data.Text = o.Data.Text
	return data, true, nil
}

var previewName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)*$`)

func parsePreview(b []byte, record func(string)) (screen.Data, error) {
	var demo previewData
	var data screen.Data
	if len(b) > maxPreviewBytes {
		return data, errors.New("preview exceeds 64 KiB")
	}
	if err := json.Unmarshal(b, &demo, json.RejectUnknownMembers(true)); err != nil {
		return data, err
	}
	// Null would otherwise silently coerce to zero for each scalar type.
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return data, err
		}
		if tok.Kind() == 'n' {
			return data, errors.New("preview fields cannot be null")
		}
	}
	if record == nil {
		record = func(string) {}
	}
	data.Values = make(map[string]any)
	data.Actions = make(map[string]func())
	if demo.Player != nil {
		if err := demo.Player.bind(&data, record); err != nil {
			return screen.Data{}, err
		}
	}
	add := func(k string, v any) error {
		if !previewName.MatchString(k) || data.Values[k] != nil || data.Actions[k] != nil {
			return fmt.Errorf("invalid or duplicate binding %q", k)
		}
		data.Values[k] = v
		return nil
	}
	for k, v := range demo.Numbers {
		if err := add(k, state.NewSignal(v)); err != nil {
			return screen.Data{}, err
		}
	}
	for k, v := range demo.Flags {
		if err := add(k, state.NewSignal(v)); err != nil {
			return screen.Data{}, err
		}
	}
	for k, v := range demo.Text {
		if err := add(k, state.NewSignal(v)); err != nil {
			return screen.Data{}, err
		}
	}
	for _, k := range demo.Actions {
		if !previewName.MatchString(k) || data.Values[k] != nil || data.Actions[k] != nil {
			return screen.Data{}, fmt.Errorf("invalid or duplicate action %q", k)
		}
		data.Actions[k] = func() { record(k) }
	}
	return data, nil
}

func (p *previewPlayer) bind(d *screen.Data, record func(string)) error {
	if p.Health < 0 || p.Health > 100 || len(p.Items) > 128 {
		return errors.New("expected health from 0 to 100 and up to 128 items")
	}
	health := state.NewSignal(float64(p.Health) / 100)
	label := state.NewSignal(fmt.Sprintf("%d%%", p.Health))
	items := make(screen.Items, len(p.Items))
	counts := make([]state.Signal[int], len(p.Items))
	d.Values["player.health"] = health.AsReadonly()
	d.Values["player.healthText"] = label.AsReadonly()
	use := func(i int) {
		if i < 0 || p.Items[i].Count == 0 {
			record("inventory.use · Empty")
			return
		}
		item := &p.Items[i]
		item.Count--
		counts[i].Set(item.Count)
		p.Health = min(100, p.Health+item.Heal)
		health.Set(float64(p.Health) / 100)
		label.Set(fmt.Sprintf("%d%%", p.Health))
		record(fmt.Sprintf("inventory.use · %s · %d left · %d%% health", item.Name, item.Count, p.Health))
	}
	for i, item := range p.Items {
		if strings.TrimSpace(item.Name) == "" || item.Count < 0 || item.Heal < 0 || item.Heal > 100 {
			return fmt.Errorf("invalid player item %d", i+1)
		}
		counts[i] = state.NewSignal(item.Count)
		items[i] = map[string]any{"name": item.Name, "icon": "", "count": counts[i].AsReadonly(), "use": func() { use(i) }}
	}
	d.Values["player.items"] = items
	d.Actions["inventory.use"] = func() {
		for i, item := range p.Items {
			if item.Count > 0 {
				use(i)
				return
			}
		}
		use(-1)
	}
	return nil
}
