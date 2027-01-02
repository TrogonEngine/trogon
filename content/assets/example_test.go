package assets_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func ExampleOpenDirSource() {
	dir, err := os.MkdirTemp("", "shader")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	const name = "light.wgsl"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("fn light() {}\n"), 0o644); err != nil {
		panic(err)
	}

	baker, err := bake.Open(bake.Config{Root: dir})
	if err != nil {
		panic(err)
	}
	defer baker.Close()
	if problems := baker.Problems(); len(problems) != 0 {
		panic(problems[0])
	}
	id, ok := baker.GUIDOf(name)
	if !ok {
		panic("shader missing from scan")
	}

	ctx := context.Background()
	dev, err := baker.Open(ctx, id)
	if err != nil {
		panic(err)
	}
	out := filepath.Join(dir, "export")
	if err := baker.Export(ctx, out); err != nil {
		panic(err)
	}
	src, err := assets.OpenDirSource(out, contract.DefaultLimits())
	if err != nil {
		panic(err)
	}
	defer src.Close()
	release, err := src.Open(ctx, id)
	if err != nil {
		panic(err)
	}
	fmt.Println("same bytes:", bytes.Equal(dev, release))
	// Output: same bytes: true
}
