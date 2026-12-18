// Package campaign shares Pineford's campaign switches between its Studio
// launcher and its player. Loading settings does not construct a town.
package campaign

import (
	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/editor/project/module"
	"github.com/trogonengine/worlds/life"
)

const ID = "pineford.life"

func Page() module.Page {
	toggle := func(id, label, help string) module.Field {
		return module.Field{ID: id, Label: label, Help: help, Default: false, Options: []module.Option{{Value: false}, {Value: true}}}
	}
	return module.Page{ID: ID, Label: "Pineford campaign", ApplyAt: "Next game launch", Fields: []module.Field{
		toggle("routines", "Daily routines", "Residents follow shifts and respond to the bell."),
		toggle("roam", "Free roaming", "Residents walk between landmarks in their spare time."),
		toggle("errands", "Delivery requests", "Residents offer letters for delivery."),
		toggle("drops", "Persistent items", "Keep dropped tools where they land, even without residents."),
	}}
}

func Read(dir, profile string) (life.Options, error) {
	f, err := project.ReadProfile(dir, profile)
	if err != nil {
		return life.Options{}, err
	}
	// A save slot has one campaign on every platform.
	values, err := Page().Resolve(f.Values.ModuleLayers("", nil)...)
	if err != nil {
		return life.Options{}, err
	}
	return life.Options{Routines: values["routines"].Value.(bool), Roaming: values["roam"].Value.(bool),
		Errands: values["errands"].Value.(bool), PersistentDrops: values["drops"].Value.(bool)}, nil
}
