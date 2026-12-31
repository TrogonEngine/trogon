package scene3d

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

type plyType struct {
	width            int
	signed, floating bool
}

var plyTypes = map[string]plyType{
	"char": {1, true, false}, "int8": {1, true, false}, "uchar": {1, false, false}, "uint8": {1, false, false},
	"short": {2, true, false}, "int16": {2, true, false}, "ushort": {2, false, false}, "uint16": {2, false, false},
	"int": {4, true, false}, "int32": {4, true, false}, "uint": {4, false, false}, "uint32": {4, false, false},
	"float": {4, true, true}, "float32": {4, true, true}, "double": {8, true, true}, "float64": {8, true, true},
}

type plyProperty struct {
	name        string
	data, count plyType
}

type plyElement struct {
	name  string
	rows  int
	props []plyProperty
}

type plyReader struct {
	data  []byte
	order binary.ByteOrder // nil for ASCII
}

var errPLYHeader = errors.New("scene3d: invalid or oversized PLY header")
var errPLYData = errors.New("scene3d: invalid PLY data")

func (r *plyReader) header() ([]plyElement, error) {
	var elements []plyElement
	var current *plyElement
	var seen map[string]bool
	rows := 0
	header := r.data[:min(len(r.data), 1<<16)]
	for line := 0; len(header) > 0; line++ {
		raw, rest, ok := bytes.Cut(header, []byte{'\n'})
		if !ok {
			break
		}
		header = rest
		r.data = r.data[len(raw)+1:]
		s := strings.Fields(string(raw))
		if line == 0 {
			if len(s) != 1 || s[0] != "ply" {
				return nil, errPLYHeader
			}
			continue
		}
		if line == 1 {
			if len(s) != 3 || s[0] != "format" || s[2] != "1.0" {
				return nil, errPLYHeader
			}
			switch s[1] {
			case "ascii":
			case "binary_little_endian":
				r.order = binary.LittleEndian
			case "binary_big_endian":
				r.order = binary.BigEndian
			default:
				return nil, errPLYHeader
			}
			continue
		}
		if len(s) == 0 || s[0] == "comment" || s[0] == "obj_info" {
			continue
		}
		switch s[0] {
		case "element":
			if len(s) != 3 || len(elements) >= 128 || current != nil && len(current.props) == 0 {
				return nil, errPLYHeader
			}
			n, err := strconv.Atoi(s[2])
			if err != nil || n < 0 || n > 4_000_000-rows || s[1] == "vertex" && n > 2_000_000 {
				return nil, errPLYHeader
			}
			rows += n
			for _, e := range elements {
				if e.name == s[1] {
					return nil, errPLYHeader
				}
			}
			elements = append(elements, plyElement{name: s[1], rows: n})
			current = &elements[len(elements)-1]
			seen = map[string]bool{}
		case "property":
			if current == nil || len(current.props) >= 128 || len(s) != 3 && len(s) != 5 {
				return nil, errPLYHeader
			}
			prop := plyProperty{name: s[len(s)-1], data: plyTypes[s[len(s)-2]]}
			if len(s) == 5 {
				prop.count = plyTypes[s[2]]
				if s[1] != "list" || prop.count.width == 0 || prop.count.floating {
					return nil, errPLYHeader
				}
			}
			if prop.data.width == 0 || seen[prop.name] {
				return nil, errPLYHeader
			}
			seen[prop.name] = true
			current.props = append(current.props, prop)
		case "end_header":
			if len(s) != 1 || current == nil || len(current.props) == 0 || rows > len(r.data) {
				return nil, errPLYHeader
			}
			return elements, nil
		default:
			return nil, errPLYHeader
		}
	}
	return nil, errPLYHeader
}

// A scalar is decoded at its declared width, including ASCII integers.
// Index and list bounds are checked separately before conversion to int.
func (r *plyReader) number(t plyType) (float64, error) {
	if r.order == nil {
		r.data = bytes.TrimLeft(r.data, " \r\n\t")
		if len(r.data) == 0 {
			return 0, io.ErrUnexpectedEOF
		}
		end := bytes.IndexAny(r.data, " \r\n\t")
		if end < 0 {
			end = len(r.data)
		}
		if end > 128 {
			return 0, errPLYData
		}
		s := string(r.data[:end])
		r.data = r.data[end:]
		if t.floating {
			return strconv.ParseFloat(s, t.width*8)
		}
		if t.signed {
			v, err := strconv.ParseInt(s, 10, t.width*8)
			return float64(v), err
		}
		v, err := strconv.ParseUint(s, 10, t.width*8)
		return float64(v), err
	}
	if len(r.data) < t.width {
		return 0, io.ErrUnexpectedEOF
	}
	b := r.data[:t.width]
	r.data = r.data[t.width:]
	switch t.width {
	case 1:
		if t.signed {
			return float64(int8(b[0])), nil
		}
		return float64(b[0]), nil
	case 2:
		v := r.order.Uint16(b)
		if t.signed {
			return float64(int16(v)), nil
		}
		return float64(v), nil
	case 4:
		v := r.order.Uint32(b)
		if t.floating {
			return float64(math.Float32frombits(v)), nil
		}
		if t.signed {
			return float64(int32(v)), nil
		}
		return float64(v), nil
	}
	return math.Float64frombits(r.order.Uint64(b)), nil
}
