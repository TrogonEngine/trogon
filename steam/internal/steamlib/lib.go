//go:build ((linux && !android) || windows) && amd64

package steamlib

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/trogonengine/goffi/ffi"
	"github.com/trogonengine/goffi/types"
)

// Lib is a loaded library. Its methods are not safe for concurrent use: one
// thread makes all calls.
type Lib struct {
	handle unsafe.Pointer
	calls  map[string]*function
	self   map[string]uint64 // interface pointers
}

type function struct {
	signature
	addr unsafe.Pointer
	cif  types.CallInterface
}

// Open loads the library at path, which must be absolute so that the system
// does not search for it elsewhere. It does not contact Steam.
func Open(path string) (*Lib, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("the path of the library is not absolute: %q", path)
	}
	handle, err := ffi.LoadLibrary(path)
	if err != nil {
		return nil, err
	}
	l := &Lib{handle: handle, calls: map[string]*function{}, self: map[string]uint64{}}
	var missing []string
	for _, s := range signatures() {
		f, err := l.function(s)
		if err != nil {
			missing = append(missing, s.symbol())
			continue
		}
		l.calls[strings.TrimPrefix(s.iface+"."+s.name, ".")] = f
	}
	if len(missing) > 0 {
		return nil, errors.Join(fmt.Errorf("the library is of another SDK version, it lacks %s", strings.Join(missing, ", ")), l.Close())
	}
	return l, nil
}

// Close unloads the library where the system can. Nothing may be called
// afterwards.
func (l *Lib) Close() error { return ffi.FreeLibrary(l.handle) }

func (l *Lib) function(s signature) (*function, error) {
	f := &function{signature: s}
	var err error
	if f.addr, err = ffi.GetSymbol(l.handle, s.symbol()); err != nil {
		return nil, err
	}
	var args []*types.TypeDescriptor
	if s.iface != "" {
		args = append(args, types.PointerTypeDescriptor)
	}
	for _, c := range s.args {
		args = append(args, descriptor(c))
	}
	return f, ffi.PrepareCallInterface(&f.cif, types.DefaultCall, descriptor([]rune(s.result)[0]), args)
}

// descriptor describes an argument or result. Integers travel as 64 bits,
// extended the way both calling conventions allow.
func descriptor(c rune) *types.TypeDescriptor {
	u8, f32, i32 := types.UInt8TypeDescriptor, types.FloatTypeDescriptor, types.SInt32TypeDescriptor
	switch c {
	case 'v':
		return types.VoidTypeDescriptor
	case 'f':
		return f32
	case 's', 'p':
		return types.PointerTypeDescriptor
	case 'D':
		return &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{u8, u8}}
	case 'A':
		return &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{i32, f32, f32, u8}}
	}
	return types.UInt64TypeDescriptor
}

// Bind gets the pointers of interfaces, ClientInterfaces or ServerInterfaces.
func (l *Lib) Bind(interfaces string) error {
	for line := range strings.Lines(interfaces) {
		name, getter, _ := strings.Cut(strings.TrimSpace(line), " ")
		f, err := l.function(signature{name: getter, result: "p"})
		if err != nil {
			return err
		}
		p := l.call(f, nil).word
		if p == 0 {
			return fmt.Errorf("the Steam client has no %s: it is out of date", getter)
		}
		l.self[name] = p
	}
	return nil
}

// Value is the result of a call.
type Value struct {
	word uint64
	data [16]byte
	text string
}

// Bool returns a bool.
func (v Value) Bool() bool { return uint8(v.word) != 0 }

// Int returns an int32 or an enum.
func (v Value) Int() int { return int(int32(v.word)) }

// Uint32 returns a uint32.
func (v Value) Uint32() uint32 { return uint32(v.word) }

// Uint64 returns a uint64.
func (v Value) Uint64() uint64 { return v.word }

// Text returns a copy of a text.
func (v Value) Text() string { return v.text }

// Bytes returns a struct returned by value.
func (v Value) Bytes() []byte { return v.data[:] }

// Call calls a function, named "User.GetSteamID" or by its full name if it
// belongs to no interface. Arguments are Go integers, bools, float32, strings,
// []byte, nil, pointers and slices of numbers, or Strings. C must not keep a
// pointer after the call. A wrong name or argument panics, as it is a mistake
// in the caller.
func (l *Lib) Call(name string, args ...any) Value {
	f := l.calls[name]
	if f == nil {
		panic("steamlib: no function " + name)
	}
	return l.call(f, args)
}

func (l *Lib) call(f *function, args []any) (v Value) {
	if len(args) != len(f.args) {
		panic(fmt.Sprintf("steamlib: %s takes %d arguments, not %d", f.name, len(f.args), len(args)))
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	words := make([]uint64, 0, 1+len(args))
	if f.iface != "" {
		self := l.self[f.iface]
		if self == 0 {
			panic("steamlib: " + f.iface + " is not bound")
		}
		words = append(words, self)
	}
	for i, a := range args {
		w, kinds := word(&pin, a)
		if !strings.Contains(kinds, f.args[i:i+1]) {
			panic(fmt.Sprintf("steamlib: argument %d of %s cannot be a %T", i+1, f.name, a))
		}
		words = append(words, w)
	}
	pointers := make([]unsafe.Pointer, len(words))
	for i := range words {
		pointers[i] = unsafe.Pointer(&words[i])
	}
	var out [2]uint64
	if _, err := ffi.CallFunction(&f.cif, f.addr, unsafe.Pointer(&out), pointers); err != nil {
		panic(fmt.Sprintf("steamlib: %s: %v", f.name, err))
	}
	v.word = out[0]
	v.data = *(*[16]byte)(unsafe.Pointer(&out))
	if f.result == "s" {
		v.text = text(out[0])
	}
	return v
}

// word turns an argument into 64 bits and names the types it fits.
func word(pin *runtime.Pinner, a any) (w uint64, kinds string) {
	switch a := a.(type) {
	case nil:
		return 0, "ps"
	case bool:
		if a {
			w = 1
		}
		return w, "b"
	case int:
		return uint64(a), "i"
	case int32:
		return uint64(a), "i"
	case uint16:
		return uint64(a), "h"
	case uint32:
		return uint64(a), "u"
	case uint64:
		return a, "U"
	case float32:
		return uint64(*(*uint32)(unsafe.Pointer(&a))), "f"
	case string:
		w, _ = slice(pin, append([]byte(a), 0))
		return w, "s"
	case []byte:
		return slice(pin, a)
	case []int32:
		return slice(pin, a)
	case []uint64:
		return slice(pin, a)
	case *bool:
		return pointer(pin, a)
	case *int32:
		return pointer(pin, a)
	case *uint16:
		return pointer(pin, a)
	case *uint32:
		return pointer(pin, a)
	case *uint64:
		return pointer(pin, a)
	case *float32:
		return pointer(pin, a)
	case Strings:
		list := make([]uint64, len(a)+1)
		for i, s := range a {
			list[i], _ = word(pin, s)
		}
		first, _ := slice(pin, list)
		return pointer(pin, &struct {
			list uint64
			n    int32
		}{first, int32(len(a))})
	}
	return 0, ""
}

func pointer[T any](pin *runtime.Pinner, p *T) (uint64, string) {
	if p == nil {
		return 0, "p"
	}
	pin.Pin(p)
	return uint64(uintptr(unsafe.Pointer(p))), "p"
}

func slice[T any](pin *runtime.Pinner, s []T) (uint64, string) {
	if len(s) == 0 {
		return 0, "p"
	}
	return pointer(pin, &s[0])
}

// foreign turns an address in C memory into a pointer. Go's collector does
// not own such memory, so the detour through &p, which keeps vet quiet, is
// safe.
func foreign(p uint64) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func text(p uint64) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(foreign(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(foreign(p)), n))
}

func bytes(p uint64, n int32) []byte {
	if p == 0 || n <= 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice((*byte)(foreign(p)), n)...)
}

// NextCallback takes the next callback of a pipe and passes a copy of its
// data to f, which may ask for the result of a call. It reports whether there
// was one.
func (l *Lib) NextCallback(pipe int32, f func(id int32, data []byte)) bool {
	// The data's address is at 8 and its size at 16 in either packing.
	var m struct {
		user, id int32
		data     uint64
		size     int32
		_        int32
	}
	if !l.Call("SteamAPI_ManualDispatch_GetNextCallback", pipe, unsafeBytes(&m)).Bool() {
		return false
	}
	defer l.Call("SteamAPI_ManualDispatch_FreeLastCallback", pipe)
	f(m.id, bytes(m.data, m.size))
	return true
}

func unsafeBytes[T any](p *T) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(p)), unsafe.Sizeof(*p))
}

// message is SteamNetworkingMessage_t as far as it is read. It has the usual
// alignment on every system.
type message struct {
	data  uint64
	size  int32
	conn  uint32
	ident [IdentitySize]byte
}

// Receive takes up to 64 messages that arrived on a channel and passes a copy
// of each to f with the Steam ID of its sender. It returns how many there
// were. Senders without a Steam ID are left out.
func (l *Lib) Receive(channel int, f func(from uint64, data []byte)) int {
	list := make([]uint64, 64)
	n := l.Call("NetworkingMessages.ReceiveMessagesOnChannel", channel, list, len(list)).Int()
	for _, p := range list[:max(n, 0)] {
		m := (*message)(foreign(p))
		if id := IdentityID(m.ident[:]); id != 0 {
			f(id, bytes(m.data, m.size))
		}
		l.release(p)
	}
	return n
}

func (l *Lib) release(message uint64) {
	f := l.calls["SteamAPI_SteamNetworkingMessage_t_Release"]
	if _, err := ffi.CallFunction(&f.cif, f.addr, nil, []unsafe.Pointer{unsafe.Pointer(&message)}); err != nil {
		panic(fmt.Sprintf("steamlib: %s: %v", f.name, err))
	}
}
