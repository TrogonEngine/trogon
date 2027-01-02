//go:build !js

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

func (v *viewer) start() error {
	if len(os.Args) > 1 {
		path := os.Args[1]
		if o, ok := example(path); ok {
			v.show(o)
		} else if filepath.Ext(path) == ".scene" {
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			o, settings, err := parseRecipe(string(src))
			if err != nil {
				return err
			}
			v.show(o)
			v.app.Scene().Effects = settings.Effects
			v.app.Scene().Shaders = settings.shaders
			v.reset()
		} else {
			var loader scene3d.Loader
			defer loader.Close()
			if len(os.Args) > 3 {
				loader.SetUSDOptions(scene3d.USDOptions{SubdivisionLevel: 2, MaterialPurpose: os.Args[3]})
			}
			result := <-loader.Load(context.Background(), path, "")
			if result.Err != nil {
				return result.Err
			}
			v.show(result.Model)
		}
	}
	if len(os.Args) > 2 {
		i, err := strconv.Atoi(os.Args[2])
		if err != nil || !v.useCamera(i) {
			return fmt.Errorf("camera must be an index from 0 to %d", len(v.cameras))
		}
	}
	v.app.OnPick = func(o *scene3d.Object) {
		if o != nil {
			fmt.Println(o.Name)
		}
	}
	return v.app.Run(v.tick)
}
