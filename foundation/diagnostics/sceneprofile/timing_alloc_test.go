//go:build trogonruntime

package sceneprofile

import (
	"testing"
	"uuid"
)

var handlerBytes []byte

func TestHandlerAllocations(t *testing.T) {
	timings := make(Timings)
	graph, script := timings.Observer(false), timings.Observer(true)
	a, b := uuid.NewV4(), uuid.NewV4()
	for _, begin := range []func(uuid.UUID) func(){graph, script} {
		end := begin(a)
		handlerBytes = make([]byte, 65)
		end()
	}
	end := graph(b)
	handlerBytes = make([]byte, 97)
	end()
	rows := []Object{{ID: b}, {ID: a}}
	timings.Apply(rows)
	if rows[1].HandlerAllocs != 2 || rows[1].HandlerAllocBytes != 130 || rows[0].HandlerAllocBytes != 97 || Compare(&rows[1], &rows[0], "allocated", false) >= 0 {
		t.Fatal(rows)
	}
}
