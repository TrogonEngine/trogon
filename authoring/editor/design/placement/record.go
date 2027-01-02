package placement

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A raw literal keeps component JSON readable. Use an escaped string if
// the scene contains a backtick.
func literal(data []byte) string {
	s := string(data)
	if strings.Contains(s, "`") {
		return strconv.Quote(s)
	}
	return "`" + s + "`"
}

// Record serializes the final state of newly placed scene objects. Allocate
// fresh keys only for entity links inside the recording. Asset IDs and links
// to pre-existing objects stay intact.
func Record(types *world.Types, entities []world.SceneEntity) (string, error) {
	if len(entities) == 0 || len(entities) > MaxObjects {
		return "", fmt.Errorf("record 1 to %d new objects", MaxObjects)
	}
	data, err := world.MarshalScene(&world.Scene{Entities: entities}, types)
	if err != nil {
		return "", err
	}
	var sc scene
	if err := json.Unmarshal(data, &sc); err != nil {
		return "", err
	}
	keys := map[uuid.UUID]string{}
	for i, obj := range sc.Entities {
		keys[obj.ID] = fmt.Sprintf("item%d", i+1)
	}
	var out strings.Builder
	out.WriteString(`// Recorded in Trogon Studio. Positions are local to each parent.
package main

import "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"

func main() {
	tool.Run(func(p *tool.Builder) {
`)
	for _, obj := range sc.Entities {
		for name, fields := range obj.Components {
			ct, ok := types.ByName(name)
			if !ok {
				return "", fmt.Errorf("cannot record unknown component %s", name)
			}
			for _, field := range ct.Schema().Fields {
				if field.Reference != "entity" {
					continue
				}
				var id uuid.UUID
				if json.Unmarshal(fields[field.Name], &id) == nil && keys[id] != "" {
					fields[field.Name] = raw(map[string]string{"$ref": keys[id]})
				}
			}
		}
		key := keys[obj.ID]
		tr, placed := obj.Components["world.transform"]
		if placed {
			var pos [3]float32
			if v, ok := tr["position"]; ok {
				if err := json.Unmarshal(v, &pos); err != nil {
					return "", err
				}
			}
			delete(tr, "position")
			if len(tr) == 0 {
				delete(obj.Components, "world.transform")
			}
			fmt.Fprintf(&out, "\t\t%s := p.Place(\"\", %g, %g, %g)\n", key, pos[0], pos[1], pos[2])
			fmt.Fprintf(&out, "\t\t%s.Key = %q\n", key, key)
			if len(obj.Components) == 0 {
				continue
			}
		}
		payload, err := json.Marshal(obj.Components)
		if err != nil {
			return "", err
		}
		if placed {
			fmt.Fprintf(&out, "\t\t%s.Components = %s\n", key, literal(payload))
		} else {
			fmt.Fprintf(&out, "\t\tp.Spawn(%q, %s)\n", key, literal(payload))
		}
	}
	out.WriteString("\t})\n}\n")
	if out.Len() > maxSource {
		return "", errors.New("recording exceeds 1 MiB")
	}
	return out.String(), nil
}

const Example = `package main

import (
	"fmt"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

func main() {
	tool.Run(func(p *tool.Builder) {
		count := p.Int("count", 4, 1, 1024)
		spacing := p.Number("spacing", 2, 0, 1000)
		label := p.Text("label", "Marker")
		if p.Bool("reverse", false) {
			spacing = -spacing
		}
		for i := range count {
			p.Place(fmt.Sprintf("%s %d", label, i+1), float64(i)*spacing, 0, 0)
		}
	})
}
`

// Create writes a new editable tool without replacing an existing one.
func Create(dir, name, source string) (string, error) {
	if !tool.ValidName(name) {
		return "", errors.New("start with a letter and use up to 64 letters, digits, dashes or underscores")
	}
	if len(source) > maxSource {
		return "", errors.New("placement tool exceeds 1 MiB")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.MkdirAll(Dir, 0755); err != nil {
		return "", err
	}
	if _, err := Libraries(root); err != nil {
		return "", err
	}
	folder := path.Join(Dir, name)
	if err := root.Mkdir(folder, 0755); err != nil {
		return "", err
	}
	file := path.Join(Dir, SourceFile(name))
	f, err := root.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", errors.Join(err, root.Remove(folder))
	}
	_, err = f.WriteString(source)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, root.Remove(file), root.Remove(folder))
	}
	return file, nil
}
