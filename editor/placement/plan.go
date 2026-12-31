// Package placement builds one set of spawn commands for Studio, headless
// authoring and MCP. Evaluation produces data and never edits a world.
package placement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/mods/luatool"
	lua "github.com/yuin/gopher-lua"
)

const Dir = "tools/placements"
const MaxObjects = 1024

type components = map[string]map[string]json.RawMessage

type Plan struct {
	Name       string
	Commands   []agent.BatchCommand
	Parameters []Parameter
	sources    luatool.Sources
}

func Libraries(root *os.Root) (fs.FS, error) {
	info, err := root.Lstat(Dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a directory", Dir)
	}
	return fs.Sub(root.FS(), Dir)
}

func List(dir string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	libs, err := Libraries(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(libs, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range entries {
		if name, ok := strings.CutSuffix(f.Name(), ".lua"); ok && f.Type().IsRegular() && luatool.ValidName(name) {
			names = append(names, name)
		}
	}
	return names, nil
}

func InProject(ctx context.Context, dir, name string) (*Plan, error) {
	return InProjectWithInputs(ctx, dir, name, nil)
}

func InProjectWithInputs(ctx context.Context, dir, name string, inputs Inputs) (*Plan, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files, err := Libraries(root)
	if err != nil {
		return nil, err
	}
	return RunWithInputs(ctx, files, name, inputs)
}

func (p *Plan) Check(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	libs, err := Libraries(root)
	if err != nil {
		return err
	}
	return p.sources.Check(libs)
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	} // only validated scalar values and fixed vectors
	return b
}

type object struct {
	ID         uuid.UUID  `json:"id"`
	Components components `json:"components"`
}

type scene struct {
	Version  int      `json:"schema_version"`
	Entities []object `json:"entities"`
}

// Run accepts place(name, x, y, z [, componentJSON [, key]]) and
// spawn(componentJSON [, key]). A field {"$ref":"key"} links two spawns.
func Run(ctx context.Context, files fs.FS, name string) (*Plan, error) {
	return RunWithInputs(ctx, files, name, nil)
}

func RunWithInputs(ctx context.Context, files fs.FS, name string, inputs Inputs) (*Plan, error) {
	p := &Plan{Name: name}
	ids := map[string]uuid.UUID{}
	total := 0
	var objects []object
	add := func(l *lua.LState, placed bool) error {
		if len(objects) >= MaxObjects {
			return fmt.Errorf("placement limit is %d", MaxObjects)
		}
		index := 1
		if placed {
			index = 5
		}
		text := l.OptString(index, "{}")
		key := l.OptString(index+1, "")
		if l.GetTop() > index+1 {
			return errors.New("too many placement arguments")
		}
		total += len(text) + len(key)
		if total > 4<<20 {
			return errors.New("placements exceed 4 MiB")
		}
		var cs components
		if err := json.Unmarshal([]byte(text), &cs); err != nil || cs == nil {
			return errors.New("use a JSON object with component names and fields")
		}
		for k, v := range cs {
			if k == "" || v == nil {
				return errors.New("expected named components with fields")
			}
		}
		if placed {
			label := l.CheckString(1)
			if len(label) > 255 {
				return errors.New("object name exceeds 255 bytes")
			}
			pos := [3]float32{}
			for i := range pos {
				n := float64(l.CheckNumber(i + 2))
				if !(math.Abs(n) <= math.MaxFloat32) {
					return errors.New("expected finite coordinates")
				}
				pos[i] = float32(n)
			}
			if cs["world.transform"] == nil {
				cs["world.transform"] = map[string]json.RawMessage{}
			}
			cs["world.transform"]["position"] = raw(pos)
			if label != "" {
				cs["world.name"] = map[string]json.RawMessage{"text": raw(label)}
			}
		}
		if len(cs) == 0 {
			return errors.New("an object needs at least one component")
		}
		obj := object{ID: uuid.NewV7(), Components: cs}
		if key != "" {
			if _, ok := ids[key]; ok {
				return fmt.Errorf("duplicate object key %q", key)
			}
			ids[key] = obj.ID
		}
		objects = append(objects, obj)
		return nil
	}
	spawn := func(placed bool) lua.LGFunction {
		return func(l *lua.LState) int {
			if err := add(l, placed); err != nil {
				l.RaiseError("%s", err)
			}
			return 0
		}
	}
	seen := map[string]bool{}
	src, err := luatool.Run(ctx, files, name, map[string]lua.LGFunction{
		"place": spawn(true), "spawn": spawn(false), "input": p.input(inputs, seen),
	})
	if err != nil {
		return nil, err
	}
	for key := range inputs {
		if !seen[key] {
			return nil, fmt.Errorf("unknown placement input %q", key)
		}
	}
	if len(objects) == 0 {
		return nil, errors.New("the script placed no objects")
	}
	p.sources = src
	for _, obj := range objects {
		cmd, err := command(obj, ids)
		if err != nil {
			return nil, err
		}
		p.Commands = append(p.Commands, cmd)
	}
	if err := p.orderParents(); err != nil {
		return nil, err
	}
	return p, nil
}

func command(obj object, ids map[string]uuid.UUID) (agent.BatchCommand, error) {
	cmd := agent.BatchCommand{Op: agent.OpSpawn, Entity: obj.ID, Components: obj.Components}
	for _, fields := range obj.Components {
		for k, val := range fields {
			if len(val) == 0 || val[0] != '{' {
				continue
			}
			var ref map[string]string
			if json.Unmarshal(val, &ref) != nil || len(ref) != 1 || ref["$ref"] == "" {
				return cmd, errors.New("expected a placement reference")
			}
			id, ok := ids[ref["$ref"]]
			if !ok {
				return cmd, fmt.Errorf("unknown placement reference %q", ref["$ref"])
			}
			fields[k] = raw(id)
		}
	}
	if fields, ok := obj.Components["world.name"]; ok {
		if len(fields) != 1 || json.Unmarshal(fields["text"], &cmd.Name) != nil {
			return cmd, errors.New("invalid world.name")
		}
		delete(obj.Components, "world.name")
	}
	if fields, ok := obj.Components["world.parent"]; ok {
		if len(fields) != 1 || json.Unmarshal(fields["entity"], &cmd.Parent) != nil {
			return cmd, errors.New("invalid world.parent")
		}
		delete(obj.Components, "world.parent")
	}
	return cmd, nil
}

// cmd.batch requires a parent to exist by the time its child is added.
func (p *Plan) orderParents() error {
	waiting := make(map[uuid.UUID]agent.BatchCommand, len(p.Commands))
	for _, c := range p.Commands {
		waiting[c.Entity] = c
	}
	seen := map[uuid.UUID]bool{}
	sorted := make([]agent.BatchCommand, 0, len(waiting))
	var visit func(uuid.UUID) error
	visit = func(id uuid.UUID) error {
		c, ok := waiting[id]
		if !ok {
			return nil
		}
		if seen[id] {
			return errors.New("placement parent cycle")
		}
		seen[id] = true
		if err := visit(c.Parent); err != nil {
			return err
		}
		delete(waiting, id)
		sorted = append(sorted, c)
		return nil
	}
	for _, c := range p.Commands {
		if err := visit(c.Entity); err != nil {
			return err
		}
	}
	p.Commands = sorted
	return nil
}

// Batch makes a request suitable for the engine's cmd.batch dry run.
func (p *Plan) Batch(target string) agent.BatchParams {
	return agent.BatchParams{World: target, Label: "Place " + p.Name, Commands: p.Commands, DryRun: true}
}

// Entities checks field types against the active Studio schema. The result
// is ready for Document.Insert, a single undoable transaction.
func (p *Plan) Entities(st world.Store) ([]world.SceneEntity, error) {
	data := scene{Version: world.SceneVersion}
	for _, cmd := range p.Commands {
		fields := make(components)
		for k, v := range cmd.Components {
			fields[k] = v
		}
		if cmd.Name != "" {
			fields["world.name"] = map[string]json.RawMessage{"text": raw(cmd.Name)}
		}
		if cmd.Parent != (uuid.UUID{}) {
			if _, found := st.Lookup(cmd.Parent); !found && !slices.ContainsFunc(p.Commands, func(c agent.BatchCommand) bool { return c.Entity == cmd.Parent }) {
				return nil, fmt.Errorf("missing parent %s", cmd.Parent)
			}
			fields["world.parent"] = map[string]json.RawMessage{"entity": raw(cmd.Parent)}
		}
		data.Entities = append(data.Entities, object{cmd.Entity, fields})
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	sc, err := world.ParseScene(b, st.Types(), world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	for _, obj := range sc.Entities {
		for _, c := range obj.Components {
			if len(c.Raw) > 0 {
				return nil, fmt.Errorf("unknown component %s", c.Name)
			}
		}
	}
	return sc.Entities, nil
}
