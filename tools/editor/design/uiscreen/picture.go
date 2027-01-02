package uiscreen

import (
	"image"
	"io/fs"
	"math"
	"path"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

// Picture draws the screen file name of files as a game window of width by
// height pixels shows it, transparent where nothing is. A small picture has
// the layout of a 1280 × 720 window, as in a game. Values and actions of the
// program are placeholders, as in the editor. Forms and pictures come from
// the folder of the file, and Files of o is not used.
//
// It shows what is saved. It shares nothing with an open [Session] and may
// run on any goroutine.
func Picture(files fs.FS, name string, width, height int, o screen.Options) (*image.RGBA, error) {
	folder, err := fs.Sub(files, path.Dir(name))
	if err != nil {
		return nil, err
	}
	scale := float64(ui.CanvasScale(width, height, 1, 1))
	if scale == 0 {
		return image.NewRGBA(image.Rectangle{}), nil
	}
	points := func(pixels int) int { return int(math.Round(float64(pixels) / scale)) }
	w, h := points(width), points(height)
	o.Files = game.Files(folder)
	o.Size = geometry.Sz(float32(w), float32(h))
	o.Data.Preview = true
	v, err := screen.Load(path.Base(name), o)
	if err != nil {
		return nil, err
	}
	window := offscreen.NewWindow(v.Root)
	defer window.Close()
	window.Resize(w, h, scale)
	img, _ := window.Draw()
	return img, nil
}
