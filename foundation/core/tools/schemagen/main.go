// Command schemagen generates component schemas, field accessors, state
// hashers and serializers from schema tags, and keeps schema.lock (blueprint
// §4.1, §7). Nothing in the engine reflects over components at run time:
// everything it needs comes from this tool's output, which is checked in.
//
// Run it with go generate from the package that defines components:
//
//	//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen
//
// A component is a struct whose doc comment has a directive line, and each
// of whose fields has a god3 tag:
//
//	// Door is a door that opens and closes.
//	//
//	//god3:component name=example.door id=1 version=1
//	type Door struct {
//	    Position mgl32.Vec3 `god3:"id=1,name=position,class=authored,unit=m"`
//	    Open     float32    `god3:"id=2,name=open,class=runtime,min=0,max=1"`
//	}
//
// Directive keys: name (stable dotted name), id (stable component ID),
// version (bumped whenever a persisted field changes). Tag keys: id (stable
// field ID), name (stable snake_case name), class (authored, editor,
// runtime or derived), and optionally min, max, unit, and kind=quat for a
// [4]float32 quaternion. Field types: bool, sized integers, float32,
// float64, [2|3|4]float32, mgl32.Vec2/Vec3/Vec4/Quat, uuid.UUID, core.Text,
// core.Array, and named types of the package over any of these. The width of an
// integer goes into the schema, so a value that does not fit is refused before
// it is written.
//
// The schema value kinds of blueprint §7 take these tag keys:
//
//	enum=closed|open      an integer's values from zero, by name
//	flags=a|b|c           an integer's bits from bit zero, by name
//	enum=@names           either, from a string constant of the package
//	ref=entity            a uuid.UUID naming an entity
//	ref=asset:mesh        a uuid.UUID naming an asset of one type
//	colour                a vec3 or vec4 holding linear RGB(A)
//	element=vec3,items=16 a core.Array: its element kind and maximum length
//	group=weapon          a local struct with its own tagged fields
//	group=move,stride=10  a fixed array of local structs
//
// Each leaf ID is the sum of its containing groups' IDs, its own ID and
// the zero-based slot times the stride of each enclosing record array.
// Each element's field IDs must fit in one stride.
//
// The semantic keys apply to each element of an array. A zero core.Array
// reads as the typed empty array. The generated setter validates arrays,
// enums and flags with core.FieldSchema.ValidateValue, so binary data
// cannot store what a command would be refused.
//
// For each component the tool writes, into schema_gen.go: an ID constant, a
// Schema method, GetField and SetField (what the command bus uses through
// the world plugin), HashState (the generated state hasher), and
// AppendState and DecodeState (the one serializer, with persistence classes
// enforced), plus RegisterSchemas for the package.
//
// It then updates schema.lock, by default at the module root, and fails
// without writing anything if an ID is reused or a persisted layout changed
// without a version bump (see package schemalock).
//
// Flags:
//
//	-first id    the first ID of a game's component namespace; the lock
//	             records it as first_id and it never moves (blueprint §7)
//	-lock path   the lock file (default: schema.lock at the module root)
//	-out name    the generated file (default: schema_gen.go)
//	-dir path    the package directory (default: the current directory)
package main

import (
	"flag"
	"fmt"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/source"
	"os"
)

func main() {
	lock := flag.String("lock", "", "schema.lock path (default: at the module root)")
	out := flag.String("out", "schema_gen.go", "generated file name, in the package directory")
	dir := flag.String("dir", ".", "package directory")
	first := flag.Uint("first", 0, "first component ID of a game namespace, recorded in the lock")
	flag.Parse()
	if *first > 1<<32-1 {
		fmt.Fprintln(os.Stderr, "schemagen: -first is above the largest component ID")
		os.Exit(2)
	}
	if err := source.Run(*dir, *lock, *out, uint32(*first)); err != nil {
		fmt.Fprintln(os.Stderr, "schemagen:", err)
		os.Exit(1)
	}
}
