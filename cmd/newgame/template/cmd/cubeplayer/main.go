// Command cubeplayer writes a sample mod that replaces the player sphere.
package main

import (
	"bytes"
	"log"
	"os"

	"github.com/trogonengine/trogon/assets/pak"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/render/testscene"
)

func main() {
	player := testscene.MeshGUID(testscene.ShapeSphere)
	cube := assets.EncodeMesh(player, testscene.MeshAsset(testscene.CubeMesh()))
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
