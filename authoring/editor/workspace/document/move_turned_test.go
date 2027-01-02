package document

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestMoveTurnedChild: the world rotation of a child that turns back what
// its parent turns can round past 1, which a scene does not hold. The child
// moves to another room all the same.
func TestMoveTurnedChild(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer func() { must(t, a.Shutdown()) }()
	parent, child, other := worldtest.ID(1), worldtest.ID(2), worldtest.ID(3)
	turn := mgl32.QuatRotate(106*float32(math.Pi)/180, mgl32.Vec3{0, 1, 0})
	entity := func(id uuid.UUID, q mgl32.Quat, more string) string {
		return fmt.Sprintf(`{"id":"%s","components":{"world.transform":{"rotation":[%v,%v,%v,%v]}%s}}`, id, q.V[0], q.V[1], q.V[2], q.W, more)
	}
	root := t.TempDir()
	open := func(name, entities string) *Document {
		t.Helper()
		must(t, os.WriteFile(filepath.Join(root, name), []byte(`{"schema_version":1,"entities":[`+entities+`]}`), 0600))
		d, err := Open(a, root, name, false)
		must(t, err)
		return d
	}
	from := open("a.scene", entity(parent, turn, "")+","+entity(child, turn.Conjugate(), `,"world.parent":{"entity":"`+parent.String()+`"}`))
	defer func() { must(t, from.Close()) }()
	to := open("b.scene", entity(other, mgl32.QuatIdent(), ""))
	defer func() { must(t, to.Close()) }()

	st, _ := world.StoreOf(from.w)
	e, _ := st.Lookup(child)
	if g, _ := world.WorldTransform(st, e); g.Rotation.W <= 1 {
		t.Fatalf("world rotation %v is in bounds", g.Rotation)
	}
	must(t, from.MoveTo(to, []uuid.UUID{child}, world.NewRefIndex(), false))
	st, _ = world.StoreOf(to.w)
	e, ok := st.Lookup(child)
	if !ok {
		t.Fatal("the child is not in the other room")
	}
	if tr := st.Get(e, world.TransformComponentID).(*world.Transform); tr.Rotation.W != 1 {
		t.Errorf("rotation %v after the move, want none", tr.Rotation)
	}
}
