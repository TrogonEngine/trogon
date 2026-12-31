//go:build !js

package main

import (
	"fmt"
	"os"

	"github.com/trogonengine/trogon/scene3d"
)

func (v *viewer) start() error {
	if len(os.Args) > 1 {
		switch path := os.Args[1]; path {
		case "radio":
		case "vases":
			v.show(vessels())
		case "knot":
			v.show(knot())
		case "columns":
			v.show(columns())
		case "grid":
			v.show(grid())
		default:
			o, err := v.app.Scene().LoadGLB(path)
			if err != nil {
				return err
			}
			v.show(o)
		}
	}
	v.app.OnPick = func(o *scene3d.Object) {
		if o != nil {
			fmt.Println(o.Name)
		}
	}
	return v.app.Run(nil)
}
