// Command effectgen writes a 2D or 3D particle effect as JSON, for
// effects.Load.
//
//	effectgen -list
//	effectgen -kind fire -seed 7 -o fire.json
//	effectgen -kind explosion -2d -colors 0.2,0.4,1 -set sources.sparks.speed=12
//	effectgen -kind magic -shader glass.wgsl -o magic.json
//	effectgen -in fire.json -set glows.glow.intensity=8 -o fire.json
//	effectgen -kind fire -fields
package main

import (
	"encoding/json/jsontext"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/graphics/effects"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "effectgen:", err)
		os.Exit(1)
	}
}

type setting struct {
	path  string
	value jsontext.Value
}

func run(args []string, out io.Writer) error {
	var r effects.Recipe
	var sets []setting
	fs := flag.NewFlagSet("effectgen", flag.ContinueOnError)
	list := fs.Bool("list", false, "list the kinds and the stock shaders")
	fields := fs.Bool("fields", false, "list every number of the effect with its range instead of writing it")
	in := fs.String("in", "", "change this effect file instead of making one from a kind")
	file := fs.String("o", "", "write here instead of to standard output")
	shader := fs.String("shader", "", "draw the main source with the WGSL particle shader in this file")
	fs.StringVar(&r.Kind, "kind", "fire", "what to make; see -list")
	fs.StringVar(&r.Name, "name", "", "name of the effect (default: its kind)")
	fs.BoolVar(&r.Flat, "2d", false, "keep the effect in a plane, for a 2D scene")
	fs.Uint64Var(&r.Seed, "seed", 0, "variation to make; 0 is the kind as designed")
	fs.BoolVar(&r.Dark, "dark", false, "cast no light")
	for _, f := range []struct {
		name, use string
		v         *float32
	}{
		{"vary", "how far a seed strays, up to 1 (default 0.3)", &r.Vary},
		{"size", "multiply every length (default 1)", &r.Size},
		{"speed", "multiply how fast particles leave (default 1)", &r.Speed},
		{"density", "multiply the number of particles (default 1)", &r.Density},
		{"time", "stretch the effect; 2 is half speed (default 1)", &r.Time},
		{"light", "multiply the light it casts (default 1)", &r.Light},
	} {
		fs.Func(f.name, f.use, func(s string) error {
			v, err := strconv.ParseFloat(s, 32)
			*f.v = float32(v)
			return err
		})
	}
	fs.Func("colors", "linear r,g,b of the main colour; repeat for accents", func(s string) error {
		var c mgl32.Vec3
		parts := strings.Split(s, ",")
		if len(parts) != 3 {
			return fmt.Errorf("want r,g,b")
		}
		for i, p := range parts {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
			if err != nil {
				return err
			}
			c[i] = float32(v)
		}
		r.Colors = append(r.Colors, c)
		return nil
	})
	fs.Func("set", "change one value, as path=json; may repeat", func(s string) error {
		path, value, ok := strings.Cut(s, "=")
		v := jsontext.Value(value)
		if !ok {
			return fmt.Errorf("want path=json")
		}
		if !v.IsValid() { // A bare word is a string.
			v, _ = jsontext.AppendQuote(nil, value)
		}
		sets = append(sets, setting{path, v})
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *list {
		fmt.Fprintln(out, "kinds:  ", strings.Join(effects.Presets(), " "))
		fmt.Fprintln(out, "shaders:", strings.Join(effects.StockShaders(), " "))
		return nil
	}

	e, err := effects.Generate(r)
	if *in != "" {
		var data []byte
		if data, err = os.ReadFile(*in); err == nil {
			e, err = effects.Load(data)
		}
	}
	if err != nil {
		return err
	}
	if *shader != "" {
		text, err := os.ReadFile(*shader)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(filepath.Base(*shader), filepath.Ext(*shader))
		if e, err = e.Set(fmt.Sprintf("shaders.%d", len(e.Shaders)), effects.Shader{Name: name, WGSL: string(text)}); err != nil {
			return err
		}
		if e, err = e.Set("sources.0.look.shader", name); err != nil {
			return err
		}
	}
	for _, s := range sets {
		if e, err = e.Set(s.path, s.value); err != nil {
			return err
		}
	}
	if *fields {
		for _, f := range e.Fields() {
			fmt.Fprintf(out, "%-40s %-12g %g to %g\n", f.Path, f.Value, f.Min, f.Max)
		}
		return nil
	}
	data, err := e.Save()
	if err != nil {
		return err
	}
	if *file != "" {
		return os.WriteFile(*file, data, 0o644)
	}
	_, err = out.Write(data)
	return err
}
