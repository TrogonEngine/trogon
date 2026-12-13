//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
)

// conn is a minimal Wayland wire connection: enough to bind a global and
// exchange messages without file descriptors.
type conn struct {
	c      *net.UnixConn
	mu     sync.Mutex
	nextID uint32
}

type message struct {
	object uint32
	opcode uint16
	args   []byte
}

func (c *conn) newID() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

// send writes one request. Arguments are uint32, int32 or string.
func (c *conn) send(object uint32, opcode uint16, args ...any) error {
	var body []byte
	for _, a := range args {
		switch v := a.(type) {
		case uint32:
			body = binary.LittleEndian.AppendUint32(body, v)
		case int32:
			body = binary.LittleEndian.AppendUint32(body, uint32(v))
		case string:
			n := len(v) + 1
			body = binary.LittleEndian.AppendUint32(body, uint32(n))
			body = append(body, v...)
			body = append(body, make([]byte, 1+(4-n%4)%4)...)
		default:
			return fmt.Errorf("fakeim: unsupported argument %T", a)
		}
	}
	msg := binary.LittleEndian.AppendUint32(nil, object)
	msg = binary.LittleEndian.AppendUint32(msg, uint32(8+len(body))<<16|uint32(opcode))
	msg = append(msg, body...)
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.c.Write(msg)
	return err
}

// read returns the next event.
func (c *conn) read() (message, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(c.c, hdr[:]); err != nil {
		return message{}, err
	}
	word := binary.LittleEndian.Uint32(hdr[4:])
	size := int(word >> 16)
	if size < 8 {
		return message{}, errors.New("fakeim: short message")
	}
	args := make([]byte, size-8)
	if _, err := io.ReadFull(c.c, args); err != nil {
		return message{}, err
	}
	return message{object: binary.LittleEndian.Uint32(hdr[:4]), opcode: uint16(word), args: args}, nil
}

// decoder reads event arguments in order.
type decoder struct {
	b   []byte
	err error
}

func (d *decoder) uint() uint32 {
	if len(d.b) < 4 {
		d.err = errors.New("fakeim: truncated argument")
		return 0
	}
	v := binary.LittleEndian.Uint32(d.b)
	d.b = d.b[4:]
	return v
}

func (d *decoder) int() int32 { return int32(d.uint()) }

func (d *decoder) string() string {
	n := int(d.uint())
	if n == 0 {
		return ""
	}
	padded := (n + 3) &^ 3
	if len(d.b) < padded {
		d.err = errors.New("fakeim: truncated string")
		return ""
	}
	s := string(d.b[:n-1])
	d.b = d.b[padded:]
	return s
}
