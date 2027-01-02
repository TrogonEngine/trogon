package livego

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/trogonengine/trogon/content/plugin"
)

// Use a fixed-size value protocol so pointers, hidden fields and external
// resources can never cross a generation boundary. Match field names and
// types as well as sizes before a candidate is allowed to run.
type codec[T any] struct {
	schema [sha256.Size]byte
	size   int
}

func newCodec[T any]() (codec[T], error) {
	var c codec[T]
	var desc strings.Builder
	var describe func(reflect.Type) error
	describe = func(t reflect.Type) error {
		fmt.Fprintf(&desc, "(%q %q %s ", t.PkgPath(), t.Name(), t.Kind())
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				field := t.Field(i)
				if !field.IsExported() {
					return fmt.Errorf("livego: unexported state field %s", field.Name)
				}
				fmt.Fprintf(&desc, "%q ", field.Name)
				if err := describe(field.Type); err != nil {
					return err
				}
			}
		case reflect.Array:
			fmt.Fprintf(&desc, "%d ", t.Len())
			if err := describe(t.Elem()); err != nil {
				return err
			}
		case reflect.Bool, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		default:
			return fmt.Errorf("livego: state must use fixed-width values, found %s", t)
		}
		desc.WriteByte(')')
		return nil
	}
	if err := describe(reflect.TypeFor[T]()); err != nil {
		return c, err
	}
	c.schema = sha256.Sum256([]byte(desc.String()))
	var zero T
	c.size = binary.Size(zero)
	if c.size < 0 || c.size > plugin.MaxPayload-len(c.schema) {
		return c, errors.New("livego: unsupported or oversized state")
	}
	return c, nil
}

func (c *codec[T]) encodeInto(data []byte, state T) ([]byte, error) {
	if cap(data) < len(c.schema)+c.size {
		data = make([]byte, len(c.schema)+c.size)
	}
	data = data[:len(c.schema)]
	copy(data, c.schema[:])
	return binary.Append(data, binary.LittleEndian, state)
}

func (c *codec[T]) decode(data []byte) (out T, err error) {
	if len(data) != len(c.schema)+c.size || !bytes.HasPrefix(data, c.schema[:]) {
		return out, errors.New("livego: incompatible gameplay state")
	}
	_, err = binary.Decode(data[len(c.schema):], binary.LittleEndian, &out)
	return out, err
}

// Serve runs the generated child entry point. Games normally call Bind.
func Serve[T any](fn func(T) T) error {
	c, err := newCodec[T]()
	if err != nil {
		return err
	}
	return plugin.Serve(os.Stdin, os.Stdout, func(op uint32, request []byte) ([]byte, error) {
		if op != plugin.FirstOperation {
			return nil, plugin.ErrRequest
		}
		state, err := c.decode(request)
		if err != nil {
			return nil, err
		}
		// Decoding copies into fixed-size values, so the request storage
		// can carry the reply after the schema check succeeds.
		return c.encodeInto(request, fn(state))
	})
}
