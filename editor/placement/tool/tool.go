// Package tool lets trusted Go programs propose scene objects for Studio.
// The host compiles a copy of this package alongside each placement tool.
// Keep it independent of the engine and third-party libraries.
package tool

import (
	"encoding/json"
	"fmt"
	"os"
)

const MaxObjects = 1024

// Result is the data sent back to Studio. The host assigns entity IDs.
type Result struct {
	Parameters []Parameter
	Objects    []*Object
}

type Object struct {
	Key, Components string
	Name            string
	Position        []float64
}

type Builder struct {
	inputs Inputs
	result Result
	err    error
}

// Place proposes an object at a position relative to its parent.
// Set the returned object's Key or Components to add links or component fields.
func (b *Builder) Place(name string, x, y, z float64) *Object {
	o := b.Spawn("", "{}")
	o.Name = name
	o.Position = []float64{x, y, z}
	return o
}

// Spawn proposes an object with the supplied scene component JSON.
// A field containing {"$ref":"key"} links to another object in this run.
func (b *Builder) Spawn(key, components string) *Object {
	o := &Object{Key: key, Components: components}
	if b.err == nil {
		if len(b.result.Objects) >= MaxObjects {
			b.err = fmt.Errorf("placement limit is %d", MaxObjects)
		} else {
			b.result.Objects = append(b.result.Objects, o)
		}
	}
	return o
}

func build(inputs Inputs, place func(*Builder)) (Result, error) {
	b := Builder{inputs: inputs}
	place(&b)
	if b.err != nil {
		return Result{}, b.err
	}
	if err := inputs.Validate(b.result.Parameters); err != nil {
		return Result{}, err
	}
	return b.result, nil
}

// Run is the entry point for a placement tool. Reserve stdout for the
// result. Write any diagnostics to stderr.
func Run(place func(*Builder)) {
	var inputs Inputs
	err := json.NewDecoder(os.Stdin).Decode(&inputs)
	if err == nil {
		var result Result
		result, err = build(inputs, place)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(result)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
