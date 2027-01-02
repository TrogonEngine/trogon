package entity_test

import (
	"encoding/json"
	"math"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestAnimation(t *testing.T) {
	c := entity.Clip{FPS: 10, Frames: 11, Tracks: []entity.Track{
		{Component: "worldtest.body", Field: "mass", Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("2"), Ease: "smooth"}, {Frame: 10, Value: json.RawMessage("6"), Ease: ""}}},
		{Component: "worldtest.body", Field: "position", Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("[1,2,3]"), Ease: ""}, {Frame: 10, Value: json.RawMessage("[5,6,7]"), Ease: ""}}},
		{Component: "worldtest.marker", Field: "kind", Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("0"), Ease: ""}, {Frame: 10, Value: json.RawMessage("1"), Ease: ""}}},
	}}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	read, err := entity.Read(fstest.MapFS{"jump.clip": {Data: b}}, "jump.clip")
	if err != nil {
		t.Fatal(err)
	}
	a, err := read.Bind(worldtest.NewTypes())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV7()
	cmds := a.Commands(nil, id, 2.5)
	if cmds[0].Field.Entity != id || cmds[0].Value.Float64() != 2.625 || cmds[1].Value.Vec3() != [3]float32{2, 3, 4} || cmds[2].Value.Uint() != 0 {
		t.Fatal(cmds)
	}
	if a.Commands(nil, id, 10)[2].Value.Uint() != 1 || a.FrameAt(1100*time.Millisecond, true) != 0 || a.FrameAt(math.MaxInt64, false) != 10 || a.FrameAt(-1, true) != 0 {
		t.Fatal("endpoint")
	}
	other := c.Clone()
	other.Tracks[0].Set(entity.Key{Frame: 0, Value: json.RawMessage("-2")})
	if _, err := other.Bind(worldtest.NewTypes()); err == nil || string(c.Tracks[0].Keys[0].Value) != "2" {
		t.Fatal("bounds or clone")
	}
	c.Tracks = append(c.Tracks, c.Tracks[1])
	if _, err := c.Bind(worldtest.NewTypes()); err == nil {
		t.Fatal("duplicate track")
	}
}

func TestPlayCommands(t *testing.T) {
	a := core.NewApp(store.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	w, err := a.CreateWorld(core.WorldConfig{Name: "test", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	c := entity.Clip{FPS: 10, Frames: 11, Tracks: []entity.Track{
		{Component: "world.transform", Field: "rotation", Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("[0,0,0,1]"), Ease: ""}, {Frame: 10, Value: json.RawMessage("[0,1,0,0]"), Ease: ""}}},
		{Component: "world.transform", Field: "position", Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("[1,0,0]"), Ease: "hold"}, {Frame: 10, Value: json.RawMessage("[3,0,0]"), Ease: ""}}},
	}}
	anim, err := c.Bind(st.Types())
	if err != nil {
		t.Fatal(err)
	}
	rest := world.Transform{}
	rest.Scale[1] = 3
	if pose := anim.TransformAt(rest, 5); pose.Position[0] != 1 || pose.Scale != rest.Scale {
		t.Fatal("sampled transform lost unkeyed fields", pose)
	}
	id := uuid.NewV7()
	obj, err := st.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Add(obj, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	if _, err := anim.Submit(w, id, time.Second/2, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Frame(time.Second / 30); err != nil {
		t.Fatal(err)
	}
	tr := st.Get(obj, world.TransformComponentID).(*world.Transform)
	if tr.Position[0] != 1 || math.Abs(float64(tr.Rotation.W)-math.Sqrt(.5)) > .0001 {
		t.Fatal(tr)
	}
	c.Tracks[0].Keys[0].Value = json.RawMessage("[0,0,0,0]")
	if _, err := c.Bind(st.Types()); err == nil {
		t.Fatal("invalid quaternion")
	}
}
