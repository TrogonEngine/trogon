package bake

import (
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// AssetReference is an authored GUID binding. Entity IDs and arbitrary
// strings are deliberately excluded.
type AssetReference struct {
	Field string
	GUID  assets.GUID
}

// MaterialReferences validates the authored material before reporting slots.
func MaterialReferences(data []byte) ([]AssetReference, error) {
	var file MaterialFile
	if err := json.Unmarshal(data, &file, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	mat, err := file.Material()
	if err != nil {
		return nil, err
	}
	var refs []AssetReference
	for slot, tex := range mat.Textures {
		if !tex.Texture.IsZero() {
			refs = append(refs, AssetReference{fmt.Sprintf("texture[%d]", slot), tex.Texture})
		}
	}
	return refs, nil
}

// SceneReferenceTypes is the shared registry used by project browsing
// and SDK preflight. Unknown game components remain opaque.
func SceneReferenceTypes() (*world.Types, error) {
	types := world.NewTypes()
	for _, ct := range []world.ComponentType{
		world.Define[gfx.MeshInstance](gfx.MeshInstance{}),
		world.Define[gfx.SceneDecal](gfx.SceneDecal{}),
		world.Define[gfx.SceneClouds](gfx.SceneClouds{}),
		world.Define[gfx.SceneVolume](gfx.SceneVolume{}),
		world.Define[gfx.ScenePostVolume](gfx.ScenePostVolume{}),
		world.Define[physics.Collider](physics.DefaultCollider()),
	} {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	return types, nil
}

// SceneReferences includes linked scenes, nested prefab instances,
// added members and overrides, without instantiating a world.
func SceneReferences(types *world.Types, data []byte) ([]AssetReference, error) {
	doc, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	var refs []AssetReference

	add := func(field string, id assets.GUID) {
		if !id.IsZero() {
			refs = append(refs, AssetReference{field, id})
		}
	}
	field := func(component string, f *core.FieldSchema, v core.Value) {
		if strings.HasPrefix(f.Reference, "asset:") {
			add(component+"."+f.Name, assets.GUID(v.UUID()))
		}
	}
	entities := func(list []world.SceneEntity) {
		for _, e := range list {
			for _, c := range e.Components {
				ct, ok := types.ByName(c.Name)
				if !ok {
					continue
				}
				for _, v := range c.Fields {
					if f, ok := ct.Schema().Field(v.ID); ok {
						field(c.Name, f, v.Value)
					}
				}
			}
		}
	}
	entities(doc.Entities)
	for _, id := range doc.Links {
		add("linked scene", assets.GUID(id))
	}
	for _, inst := range doc.Instances {
		add("prefab", assets.GUID(inst.Prefab))
		entities(inst.Added)
		for _, o := range inst.Overrides {
			if ct, ok := types.ByName(o.Component); ok && o.Raw == nil {
				for _, f := range ct.Schema().Fields {
					if f.Name == o.Field {
						field(o.Component, &f, o.Value)
					}
				}
			}
		}
	}
	return refs, nil
}
