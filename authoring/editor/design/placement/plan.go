// Package placement builds one set of spawn commands for Studio, headless
// authoring and MCP. The host only proposes changes. Run trusted Go tools.
package placement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const Dir = "tools/placements"
const MaxObjects = tool.MaxObjects

type components = map[string]map[string]json.RawMessage

type Plan struct {
	Name       string
	Commands   []agent.BatchCommand
	Parameters []Parameter
	sources    sources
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
		name := f.Name()
		if !f.IsDir() || !tool.ValidName(name) {
			continue
		}
		info, err := fs.Lstat(libs, SourceFile(name))
		if err == nil && info.Mode().IsRegular() {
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
	return p.sources.check(libs, p.Name)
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

// Run compiles and executes a trusted Go placement tool by name.
func Run(ctx context.Context, files fs.FS, name string) (*Plan, error) {
	return RunWithInputs(ctx, files, name, nil)
}

func RunWithInputs(ctx context.Context, files fs.FS, name string, inputs Inputs) (*Plan, error) {
	src, err := readSources(files, name)
	if err != nil {
		return nil, err
	}
	return src.preview(ctx, name, inputs)
}

// WithInputs reruns the previewed source. Changing a field must never
// silently pick up new Go code from disk.
func (p *Plan) WithInputs(ctx context.Context, dir string, inputs Inputs) (*Plan, error) {
	if err := p.Check(dir); err != nil {
		return nil, err
	}
	return p.sources.preview(ctx, p.Name, inputs)
}

func (src sources) preview(ctx context.Context, name string, inputs Inputs) (*Plan, error) {
	result, err := src.run(ctx, inputs)
	if err != nil {
		return nil, err
	}
	p := &Plan{Name: name, Parameters: result.Parameters, sources: src}
	if err := p.populate(result.Objects); err != nil {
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
