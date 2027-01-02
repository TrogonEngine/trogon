package code

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Scene is a reusable Go definition. Build creates a fresh simulation each time.
type Scene struct {
	name     string
	entities []*Entity
	tests    []*Test
}

func New(name string) *Scene  { return &Scene{name: name} }
func (s *Scene) Name() string { return s.name }

type Entity struct {
	scene     *Scene
	name      string
	transform world.Transform
	lamp      *gfx.SceneLight
	steps     []Step
}

func (s *Scene) Entity(name string) *Entity {
	e := &Entity{scene: s, name: name, transform: world.IdentityTransform()}
	s.entities = append(s.entities, e)
	return e
}

// ID is stable across builds and independent of declaration order.
func (e *Entity) ID() uuid.UUID {
	h := sha256.Sum256([]byte("trogon.gameplay\x00" + e.scene.name + "\x00" + e.name))
	id := uuid.UUID(h[:16])
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return id
}

func (e *Entity) At(x, y, z float32) *Entity {
	e.transform.Position = [3]float32{x, y, z}
	return e
}

func (e *Entity) Size(x, y, z float32) *Entity {
	e.transform.Scale = [3]float32{x, y, z}
	return e
}

func (e *Entity) PointLight(intensity, radius float32) *Entity {
	l := gfx.DefaultSceneLight()
	l.Intensity, l.Range = intensity, radius
	e.lamp = &l
	return e
}

// Do appends steps to the entity's per-tick program.
func (e *Entity) Do(steps ...Step) *Entity {
	e.steps = append(e.steps, steps...)
	return e
}

// Program bundles a fresh world with its test cases and Go source locations.
type Program struct {
	Name      string
	Store     world.Store
	Locations SourceMap
	Tests     []scenario.Scenario
}

// Program builds a complete scene for tools that need both the graph and tests.
func (s *Scene) Program() (*Program, error) {
	if s == nil {
		return nil, fmt.Errorf("Scene() returned nil")
	}
	st, locations, err := s.BuildMapped()
	if err != nil {
		return nil, err
	}
	return &Program{Name: s.name, Store: st, Locations: locations, Tests: s.Tests()}, nil
}

// Build validates all entities and test references before returning the store.
// Capture it with world.Capture(st, core.ScenePersist) to instantiate it in a game.
func (s *Scene) Build() (world.Store, error) {
	return s.build(nil)
}

// SourceMap indexes Go call sites by entity ID and zero-based operation.
// Reused steps point to their original constructor, including in helpers.
type SourceMap map[uuid.UUID][]string

// BuildMapped also tracks the Go file and line for each compiled operation.
func (s *Scene) BuildMapped() (world.Store, SourceMap, error) {
	sources := SourceMap{}
	st, err := s.build(sources)
	if err != nil {
		return nil, nil, err
	}
	return st, sources, nil
}

// NewStore returns an empty simulation with the same components as Build.
// Tools can restore a binary snapshot without starting the game or renderer.
func NewStore() (world.Store, error) {
	types := world.NewTypes()
	light := world.Define[gfx.SceneLight](gfx.DefaultSceneLight())
	for _, ct := range append(world.EngineTypes(), light, gameplay.GraphType()) {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	return store.NewStore(types), nil
}

func (s *Scene) build(sources SourceMap) (world.Store, error) {
	if !validName(s.name) || len(s.entities) == 0 {
		return nil, fmt.Errorf("provide a scene name and at least one entity")
	}
	st, err := NewStore()
	if err != nil {
		return nil, err
	}
	for _, e := range s.entities {
		if !validName(e.name) {
			return nil, fmt.Errorf("invalid entity name %q", e.name)
		}
		if _, ok := st.Lookup(e.ID()); ok {
			return nil, fmt.Errorf("duplicate entity %q", e.name)
		}
		if err := e.spawn(st, sources); err != nil {
			return nil, fmt.Errorf("%s: %w", e.name, err)
		}
	}
	st.HierarchyChanged()
	st.Propagate()
	names := make(map[string]bool, len(s.tests))
	for _, t := range s.tests {
		if !validName(t.spec.Name) {
			return nil, fmt.Errorf("invalid test name %q", t.spec.Name)
		}
		if names[t.spec.Name] {
			return nil, fmt.Errorf("duplicate test %q", t.spec.Name)
		}
		names[t.spec.Name] = true
		if t.err != nil {
			return nil, fmt.Errorf("%s: %w", t.spec.Name, t.err)
		}
		if _, err := t.spec.Start(st); err != nil {
			return nil, fmt.Errorf("%s: %w", t.spec.Name, err)
		}
	}
	return st, nil
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && !strings.ContainsAny(name, "\x00\r\n")
}

func (e *Entity) spawn(st world.Store, sources SourceMap) error {
	text, err := core.NewText(e.name)
	if err != nil {
		return err
	}
	var locations *[gameplay.MaxNodes]string
	if sources != nil && len(e.steps) > 0 {
		locations = new([gameplay.MaxNodes]string)
	}
	nodes, err := compile(e.steps, locations)
	if err != nil {
		return err
	}
	obj, err := st.Spawn(e.ID())
	if err != nil {
		return err
	}
	// Use the registered component setters for the same value checks as a scene.
	add := func(id core.ComponentID, value any) error {
		ct, _ := st.Types().ByID(id)
		dst, err := st.Add(obj, id)
		if err != nil {
			return err
		}
		for _, f := range ct.Schema().Fields {
			if v, ok := ct.GetField(value, f.ID); ok {
				if err := f.ValidateValue(v); err != nil {
					return fmt.Errorf("%s.%s: %w", ct.Name(), f.Name, err)
				}
				if err := ct.SetField(dst, f.ID, v); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := add(world.NameComponentID, &world.Name{Text: text}); err != nil {
		return err
	}
	if err := add(world.TransformComponentID, &e.transform); err != nil {
		return err
	}
	if e.lamp != nil {
		if err := add(gfx.SceneLightComponentID, e.lamp); err != nil {
			return err
		}
	}
	if len(nodes) == 0 {
		return nil
	}
	if err := gameplay.ValidateComponents(st, obj, nodes); err != nil {
		return err
	}
	data, err := gameplay.Encode(nodes)
	if err != nil {
		return err
	}
	if sources != nil {
		sources[e.ID()] = locations[len(locations)-len(nodes):]
	}
	return add(gameplay.GraphComponentID, &gameplay.Graph{Nodes: data})
}
