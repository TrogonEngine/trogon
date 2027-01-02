package project

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/presentation/motion"
)

func TestMotionPackage(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"assets/picture.png": buf.String(), ".author/private.png": buf.String(), ".author/motion.json": "{}"})
	d := motion.Document{Width: 8, Height: 8, FPS: 30, Frames: 3, Layers: []motion.Layer{{Kind: "image", File: ".author/private.png", Keys: []motion.Key{{Scale: 1, Opacity: 1}}}}}
	var a MotionAsset
	if err := a.Publish(dir, "score", d); err == nil {
		t.Fatal("private image in published file")
	}
	d.Layers[0].File = "assets/picture.png"
	if a.Publish(dir, "../score", d) == nil {
		t.Fatal("accepted non-local name")
	}
	if err := a.Publish(dir, "score", d); err != nil {
		t.Fatal(err)
	}
	d.Frames = 5
	if err := a.Publish(dir, "score", d); err != nil {
		t.Fatal(err)
	}
	var other MotionAsset
	if other.Publish(dir, "score", d) == nil {
		t.Fatal("overwrote an existing composition")
	}
	files, err := gameFiles(os.DirFS(dir))
	if err != nil || !slices.Equal(files, []string{"assets/picture.png", "motion/score.motion"}) {
		t.Fatal(files, err)
	}
	dst := t.TempDir()
	srcRoot, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer srcRoot.Close()
	dstRoot, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer dstRoot.Close()
	for _, name := range files {
		if err := copyInto(dstRoot, srcRoot, name); err != nil {
			t.Fatal(err)
		}
	}
	c, err := motion.Load(dstRoot.FS(), "motion/score.motion")
	if err != nil || c.Player().Seek(4) != nil {
		t.Fatal("staged player", err)
	}
	loaded, saved, err := OpenMotion(dir, "score")
	if err != nil || saved.Frames != 5 {
		t.Fatal(err, saved.Frames)
	}
	edited := bytes.Replace(loaded.data, []byte(`"Frames": 5`), []byte(`"Frames": 7`), 1)
	file := filepath.Join(dir, "motion", "score.motion")
	if err := os.WriteFile(file, edited, 0644); err != nil {
		t.Fatal(err)
	}
	if loaded.Publish(dir, "score", d) == nil {
		t.Fatal("stale overwrite")
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, edited) {
		t.Fatal("lost an external edit")
	}
}
