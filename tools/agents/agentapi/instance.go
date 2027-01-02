//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (p *Plugin) batchEntityLimit() int64 {
	return min(int64(p.limits.MaxBatchCommands), p.limits.Entities.Burst)
}

// Expand on the connection thread before charging both buckets. Idempotent
// retries are resolved before touching the asset root. The ordinary batch
// validator, undo log and dry run see exactly the same structural writes.
func (p *Plugin) expandInstances(ctx context.Context, prm *agent.BatchParams) error {
	needed := false
	for _, c := range prm.Commands {
		if c.Op == agent.OpInstance {
			needed = true
		} else if c.Prefab != (uuid.UUID{}) || len(c.Overrides) != 0 {
			return errorf(core.CodeInvalid, "prefab and overrides require op instance")
		}
	}
	if !needed {
		return nil
	}
	if p.cfg.AssetRoot == "" {
		return errorf(core.CodeInvalid, "instances require an asset root")
	}
	var types *world.Types
	if err := p.do(ctx, func() error { types, _ = p.app.Resource[*world.Types](); return nil }); err != nil {
		return err
	}
	if types == nil {
		return errorf(core.CodeInvalid, "instances require world component types")
	}
	p.assetFiles.Lock()
	defer p.assetFiles.Unlock()
	root, err := os.OpenRoot(p.cfg.AssetRoot)
	if err != nil {
		return errorf(core.CodeInternal, "cannot open asset root")
	}
	defer root.Close()
	names, err := p.indexAssets(root)
	if err != nil {
		return err
	}
	cache := map[uuid.UUID]*world.Scene{}
	budget := int(p.batchEntityLimit())
	visits := p.limits.MaxBatchCommands
	var loadErr error
	source := func(id uuid.UUID) (*world.Scene, bool) {
		visits--
		if visits < 0 {
			loadErr = errorf(core.CodeQuota, "too many nested instances")
			return nil, false
		}
		if ctx.Err() != nil {
			loadErr = ctx.Err()
			return nil, false
		}
		sc := cache[id]
		if sc == nil {
			path := names[id]
			if filepath.Ext(path) != ".prefab" {
				return nil, false
			}
			raw, err := root.ReadFile(path)
			if err != nil {
				return nil, false
			}
			sc, err = world.ParseScene(raw, types, world.SceneMigrations())
			if err != nil {
				loadErr = errorf(core.CodeInvalid, "prefab %s: %v", id, err)
				return nil, false
			}
			cache[id] = sc
		}
		budget -= len(sc.Entities)
		for _, nested := range sc.Instances {
			budget -= len(nested.Added)
		}
		if budget < 0 {
			loadErr = errorf(core.CodeQuota, "prefab expansion exceeds entity budget")
			return nil, false
		}
		return sc, true
	}
	var out []agent.BatchCommand
	for _, c := range prm.Commands {
		if c.Op != agent.OpInstance {
			out = append(out, c)
			continue
		}
		in := world.Instance{ID: c.Entity, Prefab: c.Prefab}
		if c.Entity == (uuid.UUID{}) || c.Prefab == (uuid.UUID{}) || c.KeepWorld || c.Name != "" || c.Component != "" || c.Field != "" || len(c.Components)+len(c.Values)+len(c.Value) > 0 {
			return errorf(core.CodeInvalid, "invalid instance command")
		}
		arrays := map[core.FieldRef]*arrayInput{}
		for _, o := range c.Overrides {
			ct, ok := types.ByName(o.Component)
			if !ok {
				return errorf(core.CodeInvalid, "unknown component %s", o.Component)
			}
			found := false
			for _, f := range ct.Schema().Fields {
				if f.Name != o.Field {
					continue
				}
				var v core.Value
				var err error
				if f.Kind == core.KindArray {
					// Have ExpandForPreview validate the path and insert the
					// field. Keep the actual items outside the intern table.
					key := core.FieldRef{Entity: world.SubID(c.Entity, o.Entity), Component: ct.Schema().ID, Field: f.ID}
					arrays[key], err = decodeArray(&f, o.Value)
					if err == nil {
						var empty core.Array
						empty, err = core.NewArray(f.Element, nil)
						v = core.ArrayValue(empty)
					}
				} else {
					v, err = decodeValue(f.Kind, o.Value)
				}
				if err != nil {
					return errorf(core.CodeInvalid, "override %s.%s: %v", o.Component, o.Field, err)
				}
				in.Overrides = append(in.Overrides, world.Override{Entity: o.Entity, Component: o.Component, Field: o.Field, Value: v})
				found = true
				break
			}
			if !found {
				return errorf(core.CodeInvalid, "unknown field %s.%s", o.Component, o.Field)
			}
		}
		flat, diags, err := world.ExpandForPreview(&world.Scene{Instances: []world.Instance{in}}, source, types)
		if loadErr != nil {
			return loadErr
		}
		if err != nil {
			return errorf(core.CodeInvalid, "cannot expand %s: %v", c.Prefab, err)
		}
		if len(diags) > 0 {
			return errorf(core.CodeInvalid, "cannot instance %s: %s", c.Prefab, diags[0].Detail)
		}
		before := len(out)
		out, err = appendSpawns(out, flat, types, c, arrays)
		p.roots.note(out[before:], c.Entity)
		if err != nil {
			return err
		}
	}
	if len(out) > p.limits.MaxBatchCommands {
		return errorf(core.CodeQuota, "expanded batch exceeds %d commands", p.limits.MaxBatchCommands)
	}
	prm.Commands = out
	return nil
}

// The public entity UUID replaces the derived root ID. Descendants keep
// their SubID, including nested instances. Emit parents before children.
func appendSpawns(out []agent.BatchCommand, sc *world.Scene, types *world.Types, cmd agent.BatchCommand, arrays map[core.FieldRef]*arrayInput) ([]agent.BatchCommand, error) {
	var root uuid.UUID
	members := make(map[uuid.UUID]bool, len(sc.Entities))
	children := map[uuid.UUID][]int{}
	for i, e := range sc.Entities {
		members[e.ID] = true
		var parent uuid.UUID
		for _, c := range e.Components {
			if !c.Known() {
				return nil, errorf(core.CodeInvalid, "unknown prefab component %s", c.Name)
			}
			if c.Name == "world.parent" && len(c.Fields) > 0 {
				parent = c.Fields[0].Value.UUID()
			}
		}
		if parent == (uuid.UUID{}) {
			if root != (uuid.UUID{}) {
				return nil, errorf(core.CodeInvalid, "instance requires a single prefab root")
			}
			root = e.ID
		}
		children[parent] = append(children[parent], i)
	}
	if root == (uuid.UUID{}) {
		return nil, errorf(core.CodeInvalid, "missing prefab root")
	}
	// Top-level array items remain in prefab space. Map them directly
	// into the public instance's space while emitting JSON, so neither
	// intermediate nor preview-only arrays occupy the intern table.
	remap := func(v core.Value) core.Value {
		id := world.SubID(cmd.Entity, v.UUID())
		if !members[id] {
			return v
		}
		if id == root {
			id = cmd.Entity
		}
		return core.UUIDValue(id)
	}
	queue := children[uuid.UUID{}]
	for i := 0; i < len(queue); i++ {
		e := sc.Entities[queue[i]]
		op := agent.BatchCommand{Op: agent.OpSpawn, Entity: e.ID, Components: map[string]map[string]json.RawMessage{}}
		if e.ID == root {
			op.Entity = cmd.Entity
			op.Parent = cmd.Parent
		}
		for _, c := range e.Components {
			ct, ok := types.ByName(c.Name)
			if !ok {
				return nil, errorf(core.CodeInvalid, "unknown prefab type")
			}
			values := map[string]json.RawMessage{}
			for _, f := range c.Fields {
				field, ok := ct.Schema().Field(f.ID)
				if !ok {
					return nil, errorf(core.CodeInvalid, "unknown field on %s", c.Name)
				}
				v := f.Value
				if field.Kind == core.KindArray {
					key := core.FieldRef{Entity: e.ID, Component: ct.Schema().ID, Field: f.ID}
					values[field.Name] = encodeInstanceArray(v.Array(), arrays[key], remap)
					continue
				}
				if v.Kind() == core.KindUUID && v.UUID() == root {
					v = core.UUIDValue(cmd.Entity)
				}
				switch c.Name {
				case "world.parent":
					if e.ID != root {
						op.Parent = v.UUID()
					}
				case "world.name":
					op.Name = v.Text().String()
				default:
					values[field.Name] = encodeValue(v)
				}
			}
			if c.Name != "world.name" && c.Name != "world.parent" {
				op.Components[c.Name] = values
			}
		}
		out = append(out, op)
		queue = append(queue, children[e.ID]...)
	}
	if len(queue) != len(sc.Entities) {
		return nil, errorf(core.CodeInvalid, "disconnected prefab hierarchy")
	}
	return out, nil
}

func encodeInstanceArray(a core.Array, override *arrayInput, remap func(core.Value) core.Value) json.RawMessage {
	if a.Element() != core.KindUUID {
		if override != nil {
			return override.encode()
		}
		return encodeValue(core.ArrayValue(a))
	}
	n, at := a.Len(), a.At
	if override != nil {
		n = len(override.items)
		at = func(i int) core.Value { return override.items[i] }
	}
	return appendArray(nil, n, func(i int) core.Value { return remap(at(i)) })
}
