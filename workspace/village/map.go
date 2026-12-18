package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// mapImage is a CPU-only overview. It uses the same landmark and item
// coordinates and marker colours as the in-game map.
func (g *game) mapImage() (object, error) {
	const side = 160
	img := image.NewPaletted(image.Rect(0, 0, side, side), color.Palette{
		color.RGBA{26, 40, 39, 255}, color.RGBA{121, 109, 89, 255}, color.White,
		color.RGBA{110, 230, 187, 255}, color.RGBA{241, 147, 83, 255},
		color.RGBA{251, 204, 74, 255}, color.RGBA{83, 154, 255, 255}, color.RGBA{235, 85, 62, 255},
	})
	dot := func(c cell, r, index int) {
		x, y := side/2+3*int(c.X), side/2+3*int(c.Z)
		draw.Draw(img, image.Rect(x-r, y-r, x+r+1, y+r+1), image.NewUniform(img.Palette[index]), image.Point{}, draw.Src)
	}
	for _, road := range g.net.Roads {
		for _, c := range road.Cells {
			dot(c, 1, 1)
		}
	}
	for _, l := range g.net.Landmarks {
		if g.town.RoadBlocked(l.Cell) {
			dot(l.Cell, 3, 7)
		} else {
			dot(l.Cell, 3, 2)
		}
	}
	for _, r := range cast {
		if a, ok := g.town.Lookup(r.ID); ok {
			dot(a.Position, 2, 3)
		}
	}
	for _, it := range g.town.GroundItems(g.net.Region) {
		dot(it.Placement.Cell, 2, 4)
	}
	if j, ok := g.active(); ok {
		if a, found := g.town.Lookup(j.To); found {
			dot(a.Position, 3, 5)
		}
	}
	dot(g.player, 2, 6)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return object{"type": "image", "mimeType": "image/png", "data": buf.Bytes()}, nil
}
