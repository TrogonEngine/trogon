package replicate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/network/netcode"
)

const (
	// MaxComponents is how many components a [Layout] can have.
	MaxComponents = 64
	// MaxComponent is how many bytes one component may take.
	MaxComponent = netcode.MaxState - 80

	transformName = "world.transform"
	parentName    = "world.parent"

	fields = core.ClassMask(1<<core.Authored | 1<<core.Runtime)
)

// What [Client.Err] and [View.Receive] return.
var (
	// ErrLayout means that the two sides have different components.
	ErrLayout = errors.New("replicate: the other side has a different layout")
	// ErrMalformed means bytes that no correct other side sends.
	ErrMalformed = errors.New("replicate: malformed state")
)

// Component names a component that travels.
type Component struct {
	Name string // such as "world.transform"
	// OwnerOnly sends it only to the owner of the entity, such as the cards
	// in a hand.
	OwnerOnly bool
}

// Layout is the list of components that travel. Both sides need the same.
type Layout struct {
	types     []*world.ComponentType
	ownerOnly []bool
	print     uint32
	transform int // its index, or -1
	parent    int
}

// NewLayout looks the components up in types, the resource of the App.
func NewLayout(types *world.Types, components ...Component) (*Layout, error) {
	if len(components) == 0 || len(components) > MaxComponents {
		return nil, fmt.Errorf("replicate: %d components, want 1 to %d", len(components), MaxComponents)
	}
	l := &Layout{transform: -1, parent: -1}
	h := fnv.New32a()
	seen := map[string]bool{}
	for i, c := range components {
		ct, ok := types.ByName(c.Name)
		if !ok {
			return nil, fmt.Errorf("replicate: no component %q", c.Name)
		}
		if !ct.Stored(fields) {
			return nil, fmt.Errorf("replicate: %q has no authored or runtime fields", c.Name)
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("replicate: %q is listed twice", c.Name)
		}
		seen[c.Name] = true
		switch c.Name {
		case transformName:
			l.transform = i
		case parentName:
			l.parent = i
		}
		l.types = append(l.types, ct)
		l.ownerOnly = append(l.ownerOnly, c.OwnerOnly)
		fmt.Fprintf(h, "%d %s %x %v\n", ct.ID(), c.Name, ct.Schema().Fingerprint(), c.OwnerOnly)
	}
	l.print = h.Sum32()
	return l, nil
}

// placement has the bits of the components that say where an entity is.
func (l *Layout) placement() (mask uint64) {
	for _, i := range [2]int{l.transform, l.parent} {
		if i >= 0 {
			mask |= 1 << i
		}
	}
	return mask
}

// The server's state:
//
//	print[4] seq tick interval applied {record}
//
// The numbers without a size are varints. applied is one more than the tick of
// the last command, or 0 in all states of a Send but the first. A record is
//
//	entity<<3|late<<2|kind id[16] owned[1] mask {size+1 bytes}
//
// with id and owned only if the kind is not recordUpdate, and nothing after
// them if it is recordHide or recordGone. late is 1 if an earlier Send had no
// room for the news of the entity. The mask has a bit for each component
// that follows, and the size 0 removes it.
//
// The player's state is print[4] newest have[8]: the newest seq that arrived,
// and a bit for each of the 64 up to it, the lowest for newest itself.
const (
	recordUpdate = iota
	recordShow   // the entity is new, or its owner changed
	recordHide   // it is out of sight
	recordGone   // it was destroyed
)

const (
	// The most each part of a state takes.
	stateHead  = 4 + 4*binary.MaxVarintLen64
	recordHead = binary.MaxVarintLen32 + 16 + 1
	maskSize   = binary.MaxVarintLen64
	valueHead  = binary.MaxVarintLen16

	haveBits = 64
)

// The largest component fits into a state of its own.
const _ = uint(netcode.MaxState - stateHead - recordHead - maskSize - valueHead - MaxComponent)

// reader takes numbers off the front of a state. After the first that is
// missing, bad is set.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n int) []byte {
	if r.bad || n < 0 || n > len(r.b) {
		r.bad = true
		return nil
	}
	b := r.b[:n]
	r.b = r.b[n:]
	return b
}

func (r *reader) number() uint64 {
	v, n := binary.Uvarint(r.b)
	if r.bad || n <= 0 {
		r.bad = true
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) print() uint32 {
	if b := r.take(4); b != nil {
		return binary.BigEndian.Uint32(b)
	}
	return 0
}
