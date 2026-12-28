package alembic

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

// A long name is repeated by all that lies below it.
func TestLongPaths(t *testing.T) {
	g := group{f: &file{b: make([]byte, 1<<20)}}
	name := string(make([]byte, 1<<20))
	const n = 300 // empty sets without a name, five bytes of zeros each
	le := binary.LittleEndian
	at := uint64(16)
	le.PutUint64(g.f.b[at:], 5*n)
	g.children = le.AppendUint64(make([]byte, 8*n), at|dataBit)
	if _, err := (&Archive{metadata: []Metadata{{}}}).properties(g, name, 0); !errors.Is(err, ErrFormat) {
		t.Errorf("%d properties below a name of %d bytes: %v", n, len(name), err)
	}
}

// Many sets that all name one group would hold gigabytes from a small file.
func TestSharedGroups(t *testing.T) {
	const k = 100
	le := binary.LittleEndian
	b := []byte("Ogawa\xff\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
	data := func(d []byte) uint64 {
		at := uint64(len(b))
		b = append(le.AppendUint64(b, uint64(len(d))), d...)
		return at | dataBit
	}
	group := func(children ...uint64) uint64 {
		at := uint64(len(b))
		b = le.AppendUint64(b, uint64(len(children)))
		for _, c := range children {
			b = le.AppendUint64(b, c)
		}
		return at
	}
	sampling := le.AppendUint64(le.AppendUint32(nil, 1), math.Float64bits(1))
	sampling = le.AppendUint64(le.AppendUint32(sampling, 1), 0)
	head := data(make([]byte, 5*k)) // an empty set without a name takes five bytes
	shared := make([]uint64, k+1)
	shared[k] = head
	inner := group(shared...)
	for i := range k {
		shared[i] = inner
	}
	top := group(group(shared...), data(make([]byte, 32)))
	root := group(data(nil), data(nil), top, data(nil), data(sampling), dataBit)
	le.PutUint64(b[8:], root)
	if _, err := Open(b); !errors.Is(err, ErrFormat) {
		t.Errorf("%d properties from %d bytes: %v", k*k, len(b), err)
	}
}
