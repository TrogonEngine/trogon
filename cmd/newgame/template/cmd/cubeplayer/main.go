// Command cubeplayer writes a sample mod that replaces the player sphere.
package main

import (
	"bytes"
	"log"
	"os"

	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func main() {
	player := shapes.MeshGUID(shapes.Sphere)
	cube := assets.EncodeMesh(player, shapes.MeshAsset(shapes.CubeMesh()))
	var buf bytes.Buffer
	if err := pak.Write(&buf, []pak.Entry{{GUID: player, Data: cube}}); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll("mods", 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("mods/cubeplayer.pak", buf.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
