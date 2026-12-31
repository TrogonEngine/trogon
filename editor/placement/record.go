package placement

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/mods/luatool"
)

// Quote strings as Lua long strings even if authored text contains quotes,
// brackets, backslashes or line breaks.
func long(s string) string {
	eq := "="
	for strings.Contains(s, "]"+eq+"]") {
		eq += "="
	}
	return "[" + eq + "[" + s + "]" + eq + "]"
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
	out.WriteString("-- Recorded in Trogon Studio. Positions are local to each parent.\n")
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
		if tr, ok := obj.Components["world.transform"]; ok {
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
			fmt.Fprintf(&out, "place(\"\", %g, %g, %g, ", pos[0], pos[1], pos[2])
		} else {
			out.WriteString("spawn(")
		}
		payload, err := json.Marshal(obj.Components)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s, %q)\n", long(string(payload)), keys[obj.ID])
	}
	if out.Len() > luatool.MaxSource {
		return "", errors.New("recording exceeds 1 MiB")
	}
	return out.String(), nil
}

const Example = `-- Change these fields in the placement preview.
local count = input("count", 4, 1, 1024, true)
local spacing = input("spacing", 2, 0, 1000)
local label = input("label", "Marker")
local reverse = input("reverse", false)
if reverse then spacing = -spacing end
local function row(count, y)
    for i = 1, count do
        place(label .. " " .. i, (i - 1) * spacing, y, 0)
    end
end
row(count, 0)
`

// Create writes a new editable tool without replacing an existing one.
func Create(dir, name, source string) (string, error) {
	if !luatool.ValidName(name) {
		return "", errors.New("start with a letter and use up to 64 letters, digits, dashes or underscores")
	}
	if len(source) > luatool.MaxSource {
		return "", errors.New("script exceeds 1 MiB")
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
	file := path.Join(Dir, name+".lua")
	f, err := root.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(source)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, root.Remove(file))
	}
	return file, nil
}
