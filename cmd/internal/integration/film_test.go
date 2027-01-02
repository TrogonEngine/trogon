package integration_test

import (
	"image"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/media/photo"
	"github.com/trogonengine/trogon/graphics/render/media/video"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
)

// longFilm is a dark film of a hundred seconds.
type longFilm struct{}

func (longFilm) Size() (int, int)               { return 8, 8 }
func (longFilm) Frames() int                    { return 1000 }
func (longFilm) Start(i int) time.Duration      { return time.Duration(i) * time.Second / 10 }
func (longFilm) Decode(int, *image.NRGBA) error { return nil }

// A film keeps the time of the game at every frame rate, in slow motion and
// in the photo mode, whether or not anything else moves.
func TestFilmFollowsGame(t *testing.T) {
	src, g := assetsplugin.NewMemSource(), assets.NewGUID()
	if err := src.Put(assets.EncodeMesh(g, triangle())); err != nil {
		t.Fatal(err)
	}
	sr := scenerender.NewPlugin(scenerender.Config{Width: 64, Height: 36, Video: func(uuid.UUID) (video.Decoder, error) { return longFilm{}, nil }})
	pics := photo.NewPlugin(photo.Config{Dir: t.TempDir()})
	app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}), store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), sr, pics)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	a := &sceneApp{app: app, w: w, s: s}
	add := func(e world.Entity, c core.ComponentID) any {
		v, err := s.Add(e, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cam := world.IdentityTransform()
	cam.Position = mgl32.Vec3{0, 0, 5}
	a.spawn(t, 1, uuid.UUID{}, cam, func(e world.Entity) { add(e, gfx.CameraComponentID) })
	a.spawn(t, 2, uuid.UUID{}, world.IdentityTransform(), func(e world.Entity) {
		add(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = uuid.UUID(g)
		add(e, gfx.SceneVideoComponentID).(*gfx.SceneVideo).Video = uuid.UUID{1}
	})
	run := func(hz int, each func()) {
		for range 2 * hz {
			if each != nil {
				each()
			}
			if err := app.Frame(time.Second / time.Duration(hz)); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(60, nil)
	film := sr.Film(id(2))
	follows := func(what string, hz int, each func()) {
		t.Helper()
		from, tick := film.Time(), app.Clock().Tick()
		run(hz, each)
		got, want := (film.Time() - from).Seconds(), float64(app.Clock().Tick()-tick)/60
		if d := got - want; d > .05 || d < -.05 {
			t.Errorf("%s: the film ran %.2f s and the game %.2f s", what, got, want)
		}
	}
	for _, hz := range []int{30, 60, 144, 240} {
		follows("a still scene", hz, nil)
	}
	app.Clock().SetTimeScale(.25)
	follows("slow motion", 60, func() {
		e, _ := s.Lookup(id(1))
		s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] += .001
		s.Touch()
	})
	app.Clock().SetTimeScale(1)
	if err := pics.Enter(photo.Options{}); err != nil {
		t.Fatal(err)
	}
	follows("the photo mode", 60, func() { pics.Move(photo.Controls{Yaw: .01}, time.Second/60) })
	pics.Leave()
}
