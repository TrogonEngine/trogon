package usd

import (
	"math"
)

// Numeric tags from OpenUSD sdf/crateDataTypes.h. Scalar vectors repeat
// the same double / float / half / int sequence for widths 2, 3 and 4.
const (
	tBool           = 1
	tUChar          = 2
	tInt            = 3
	tUint           = 4
	tInt64          = 5
	tUint64         = 6
	tHalf           = 7
	tFloat          = 8
	tDouble         = 9
	tString         = 10
	tToken          = 11
	tAsset          = 12
	tMat2           = 13
	tMat4           = 15
	tQuatD          = 16
	tQuatH          = 18
	tVec2D          = 19
	tVec4I          = 30
	tDict           = 31
	tTokenList      = 32
	tPathExpression = 57
	tStringList     = 33
	tValueBlock     = 51
	tPaths          = 34
	tRefs           = 35
	tInt64List      = 37
	tTokens         = 41
	tSpecifier      = 42
	tSelection      = 45
	tTimes          = 46
	tPayload        = 47
	tOffsets        = 49
	tPayloadList    = 55
	tDoubles        = 48
	tStrings        = 50
)

func (c *crate) charge(n int) {
	if n < 0 || n > c.remaining {
		reject("decoded value budget exceeded")
	}
	c.remaining -= n
}
func half(bits uint16) float64 {
	mantissa := int(bits & 1023)
	exponent := int(bits >> 10 & 31)
	if exponent == 31 {
		reject("non-finite half")
	}
	if exponent == 0 {
		exponent = 1
	} else {
		mantissa += 1024
	}
	if bits&32768 != 0 {
		mantissa = -mantissa
	}
	return math.Ldexp(float64(mantissa), exponent-25)
}
func (r *cursor) scalar(t int) float64 {
	switch t {
	case tBool, tUChar:
		return float64(r.byte())
	case tInt:
		return float64(int32(r.u32()))
	case tUint, tSpecifier:
		return float64(r.u32())
	case tInt64:
		return float64(int64(r.u64()))
	case tUint64:
		return float64(r.u64())
	case tHalf:
		return half(r.u16())
	case tFloat:
		return float64(math.Float32frombits(r.u32()))
	case tDouble:
		return math.Float64frombits(r.u64())
	}
	reject("unsupported numeric value")
	return 0
}

func (c *crate) value(rep uint64, depth int) (out Value) {
	c.charge(1)
	tag := int(byte(rep >> 48))
	payload := rep & ((1 << 48) - 1)
	array, inline, compressed := rep>>63 != 0, rep&(1<<62) != 0, rep&(1<<61) != 0
	if array && payload == 0 {
		return
	}
	var r cursor
	if !inline {
		r = c.at(payload)
	}
	if tag == tTimes {
		if depth != 0 || inline || array {
			reject("invalid time sample encoding")
		}
		r.relative()
		times := c.value(r.u64(), 1).Numbers
		r.relative()
		n := r.size(500000)
		if n != len(times) {
			reject("invalid sample count")
		}
		for _, t := range times {
			rep := r.u64()
			v := c.value(rep, 1)
			s := v.sample(t)
			s.Blocked = byte(rep>>48) == tValueBlock
			out.Samples = append(out.Samples, s)
		}
		if err := out.sortSamples(); err != nil {
			reject(err.Error())
		}
		return
	}
	switch tag {
	case tDict:
		if depth > 1 || array {
			reject("invalid clip dictionary")
		}
		out.Dict = map[string]Value{}
		if inline {
			if payload != 0 {
				reject("invalid inline dictionary")
			}
			return
		}
		for range r.size(100000) {
			key := c.str(r.u32())
			r.relative()
			out.Dict[key] = c.value(r.u64(), depth+1)
		}
		return
	case tSelection:
		for range r.size(100000) {
			c.charge(2)
			out.Strings = append(out.Strings, c.str(r.u32()), c.str(r.u32()))
		}
		return
	case tOffsets:
		for range r.size(100000) {
			c.charge(2)
			out.Numbers = append(out.Numbers, r.scalar(tDouble), r.scalar(tDouble))
		}
		return
	case tPaths, tRefs, tInt64List, tStringList, tTokenList, tPayload, tPayloadList:
		return c.list(&r, tag)
	}
	count := 1
	switch tag {
	case tTokens, tDoubles, tStrings:
		count = r.size(2000000)
		if tag == tTokens {
			tag = tToken
		} else if tag == tDoubles {
			tag = tDouble
		} else {
			tag = tString
		}
	default:
		if array {
			if c.version < 7 {
				count = int(r.u32())
			} else {
				count = r.size(6000000)
			}
		}
	}
	if count < 0 || count > 6000000 {
		reject("array too large")
	}
	if tag == tPathExpression {
		tag = tString
	}
	if tag == tString || tag == tToken || tag == tAsset {
		c.charge(2 * count)
		if count > 500000 {
			reject("string table too large")
		}
		for range count {
			i := uint32(payload)
			if !inline {
				i = r.u32()
			}
			if tag == tString || tag == tAsset && !inline {
				out.Strings = append(out.Strings, c.str(i))
			} else {
				out.Strings = append(out.Strings, c.token(i))
			}
		}
		return
	}
	if tag == tInt64 && array {
		c.charge(count)
		if compressed {
			out.IDs = r.integers64(count)
		} else {
			out.IDs = make([]int64, count)
			for i := range out.IDs {
				out.IDs[i] = int64(r.u64())
			}
		}
		return
	}
	width, base := 1, tag
	switch {
	case tag >= tVec2D && tag <= tVec4I:
		width = 2 + (tag-tVec2D)/4
		base = [4]int{tDouble, tFloat, tHalf, tInt}[(tag-tVec2D)%4]
	case tag >= tQuatD && tag <= tQuatH:
		width = 4
		base = [3]int{tDouble, tFloat, tHalf}[tag-tQuatD]
	case tag >= tMat2 && tag <= tMat4:
		width = (tag - tMat2 + 2) * (tag - tMat2 + 2)
		base = tDouble
	case tag >= tBool && tag <= tDouble || tag == tSpecifier:
	default:
		return
	}
	c.charge(count * width)
	values := make([]float64, count*width)
	switch {
	case inline:
		if count != 1 {
			reject("invalid inline array")
		}
		switch {
		case tag >= tMat2 && tag <= tMat4:
			n := tag - tMat2 + 2
			for i := range n {
				values[i*(n+1)] = float64(int8(payload >> (8 * i)))
			}
		case width > 1:
			for i := range width {
				values[i] = float64(int8(payload >> (8 * i)))
			}
		case base == tFloat || base == tDouble:
			values[0] = float64(math.Float32frombits(uint32(payload)))
		case base == tHalf:
			values[0] = half(uint16(payload))
		case base == tInt || base == tInt64:
			values[0] = float64(int32(payload))
		default:
			values[0] = float64(uint32(payload))
		}
	case compressed:
		if width != 1 {
			reject("unsupported vector compression")
		}
		var table []float64
		if base == tFloat || base == tDouble || base == tHalf {
			switch r.byte() {
			case 'i':
			case 't':
				n := int(r.u32())
				if n <= 0 || n > count {
					reject("invalid lookup table size")
				}
				table = make([]float64, n)
				for i := range table {
					table[i] = r.scalar(base)
				}
			default:
				reject("unknown floating point compression")
			}
		}
		for i, x := range r.integers(count) {
			if table != nil {
				if x < 0 || int(x) >= len(table) {
					reject("invalid table index")
				}
				values[i] = table[x]
			} else {
				values[i] = float64(x)
			}
		}
	default:
		for i := range values {
			values[i] = r.scalar(base)
		}
	}
	for _, f := range values {
		if math.IsNaN(f) || math.Abs(f) > math.MaxFloat32 {
			reject("non-finite or oversized value")
		}
	}
	// GfQuat stores its imaginary vector before the real part in a crate.
	if tag >= tQuatD && tag <= tQuatH {
		for i := 0; i < len(values); i += 4 {
			values[i], values[i+1], values[i+2], values[i+3] = values[i+3], values[i], values[i+1], values[i+2]
		}
	}
	out.Numbers = values
	return
}

// An explicit empty operation is significant. It clears any weaker list.
func (c *crate) list(r *cursor, tag int) (out Value) {
	flags := byte(3)
	if tag != tPayload {
		flags = r.byte()
	}
	if flags&1 != 0 && flags&2 == 0 {
		out.Edits = []Edit{{}}
	}
	for _, part := range []struct {
		flag byte
		op   string
	}{
		{2, ""}, {4, "add"}, {32, "prepend"}, {64, "append"}, {8, "delete"}, {16, "reorder"},
	} {
		if flags&part.flag == 0 {
			continue
		}
		n := 0
		if tag == tPayload {
			n = 1
		} else {
			n = r.size(100000)
		}
		e := Edit{Op: part.op}
		for range n {
			c.charge(2)
			it := Item{Scale: 1}
			switch tag {
			case tInt64List:
				id := int64(r.u64())
				if part.flag != 8 && part.flag != 16 {
					out.IDs = append(out.IDs, id)
				}
				continue
			case tTokenList:
				it.Target = c.token(r.u32())
			case tStringList:
				it.Target = c.str(r.u32())
			case tPaths:
				it.Target = c.path(r.u32())
			default:
				it.Asset = c.str(r.u32())
				it.Target = c.path(r.u32())
				if tag == tRefs || c.version >= 8 {
					it.Offset, it.Scale = r.scalar(tDouble), r.scalar(tDouble)
				}
				if tag == tRefs {
					for range r.size(100000) {
						c.charge(2)
						r.u32() // custom data key
						r.relative()
						r.u64() // nested value representation
					}
				}
			}
			e.Items = append(e.Items, it)
			if part.flag != 8 && part.flag != 16 {
				out.Strings = append(out.Strings, it.Target)
			}
		}
		if tag != tInt64List {
			out.Edits = append(out.Edits, e)
		}
	}
	return
}
