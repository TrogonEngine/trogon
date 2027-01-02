//go:build !trogonheap

package sceneprofile

import (
	"reflect"

	"github.com/trogonengine/trogon/foundation/core"
)

// HeapBlocksEnabled reports whether this build can inspect allocator slots.
const HeapBlocksEnabled = false

// Stock Go has no slot lookup. The ordinary byte-range scan still runs.
type blockList struct{}
type blockCache struct{}
type blockOwners struct{}

func (*blockList) reset()                                                   {}
func (*blockList) add(reflect.Value)                                        {}
func (*blockList) array(core.Array)                                         {}
func (*blockList) component(any, *blockCache)                               {}
func (blockOwners) visitObject(*Snapshot, int, blockList, []*sharedPayload) {}
