package procedural_test

import (
	"context"
	"fmt"
	"log"

	"github.com/trogonengine/trogon/environment/procedural"
)

func ExampleGraph_Walk() {
	g, err := procedural.Compile([]procedural.Node{
		{ID: "height", Eval: func(s procedural.Sample, _ []int64) (int64, error) {
			return int64(s.X)*2 + int64(s.Z), nil
		}},
	}, "height")
	if err != nil {
		log.Fatal(err)
	}
	err = g.Walk(context.Background(), 42, procedural.Region{MinX: -1, MaxX: 1, MaxZ: 2}, func(x, z int32, values []int64) error {
		fmt.Println(x, z, values[0])
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	// Output:
	// -1 0 -2
	// 0 0 0
	// -1 1 -1
	// 0 1 1
}
