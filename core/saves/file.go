package saves

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"time"
)

// A save is one file:
//
//	"trogsave"            8 bytes
//	header, picture size  two little-endian uint32
//	header                JSON
//	picture               PNG, may be empty
//	SHA-256               of all of the above, the save's revision
//	payload               its size and SHA-256 are in the header
//
// A listing reads all but the payload.
const (
	magic      = "trogsave"
	prefixSize = len(magic) + 8
	format     = 1

	maxHeader  = 64 << 10
	maxPicture = 1 << 20

	// PictureWidth and PictureHeight are the most a save's picture has.
	PictureWidth, PictureHeight = 320, 180
)

type header struct {
	Format  int       `json:"format"`
	Name    string    `json:"name"`
	Saved   time.Time `json:"saved"`
	Played  int64     `json:"played_ms"`
	Schema  int       `json:"schema"`
	Payload int64     `json:"payload"`
	Sum     string    `json:"payload_sha256"`
}

func damaged(why string) error { return fmt.Errorf("%w: %s", ErrDamaged, why) }

func encode(h header, picture, payload []byte) ([]byte, error) {
	sum := sha256.Sum256(payload)
	h.Format, h.Payload, h.Sum = format, int64(len(payload)), hex.EncodeToString(sum[:])
	head, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 0, prefixSize+len(head)+len(picture)+sha256.Size+len(payload))
	b = append(b, magic...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(head)))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(picture)))
	b = append(append(b, head...), picture...)
	sum = sha256.Sum256(b)
	return append(append(b, sum[:]...), payload...), nil
}

// readInfo reads up to the payload of a save of size bytes. A save this
// game is too old for comes back with Info.Err set and no error.
func readInfo(r io.Reader, size int64, schema int) (Info, header, error) {
	fail := func(err error) (Info, header, error) {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = damaged("the file is cut short")
		} else if !errors.Is(err, ErrDamaged) {
			err = fmt.Errorf("%w: %w", ErrDamaged, err)
		}
		return Info{}, header{}, err
	}
	prefix := make([]byte, prefixSize)
	if _, err := io.ReadFull(r, prefix); err != nil {
		return fail(err)
	}
	if string(prefix[:len(magic)]) != magic {
		return fail(damaged("not a save file"))
	}
	head := int64(binary.LittleEndian.Uint32(prefix[len(magic):]))
	picture := int64(binary.LittleEndian.Uint32(prefix[len(magic)+4:]))
	if head > maxHeader || picture > maxPicture {
		return fail(damaged("the sizes are wrong"))
	}
	rest := make([]byte, head+picture+sha256.Size)
	if _, err := io.ReadFull(r, rest); err != nil {
		return fail(err)
	}
	body, stored := rest[:head+picture], rest[head+picture:]
	sum := sha256.Sum256(append(prefix, body...))
	if !bytes.Equal(sum[:], stored) {
		return fail(damaged("the checksum differs"))
	}
	var h header
	if err := json.Unmarshal(body[:head], &h); err != nil {
		return fail(err)
	}
	info := Info{
		Name: h.Name, Saved: h.Saved, Played: time.Duration(h.Played) * time.Millisecond, Schema: h.Schema,
		Size: size, Revision: hex.EncodeToString(sum[:]), Picture: body[head:],
	}
	if h.Format > format || h.Schema > schema {
		info.Err = fmt.Errorf("%w: it has version %d, this game reads up to %d", ErrNewer, h.Schema, schema)
	}
	if h.Format <= format && int64(prefixSize)+int64(len(rest))+h.Payload != size {
		return fail(damaged("the file has the wrong size"))
	}
	return info, h, nil
}

// readAll also checks the payload.
func readAll(data []byte, schema int) (Info, []byte, error) {
	r := bytes.NewReader(data)
	info, h, err := readInfo(r, int64(len(data)), schema)
	if err != nil || h.Format > format {
		return info, nil, err
	}
	payload := data[len(data)-r.Len():]
	if sum := sha256.Sum256(payload); hex.EncodeToString(sum[:]) != h.Sum {
		return Info{}, nil, damaged("the checksum of the payload differs")
	}
	return info, payload, nil
}

// shrink returns img as a PNG that fits PictureWidth by PictureHeight.
func shrink(img image.Image) ([]byte, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, nil
	}
	size := img.Bounds().Size()
	src := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(src, src.Rect, img, img.Bounds().Min, draw.Src)
	w, h := size.X, size.Y
	if w > PictureWidth {
		w, h = PictureWidth, max(1, h*PictureWidth/w)
	}
	if h > PictureHeight {
		w, h = max(1, w*PictureHeight/h), PictureHeight
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := y*size.Y/h, (y+1)*size.Y/h
		for x := range w {
			x0, x1 := x*size.X/w, (x+1)*size.X/w
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[sy*src.Stride+x0*4 : sy*src.Stride+x1*4]
				for i, v := range row {
					sum[i%4] += int(v)
				}
			}
			n := (y1 - y0) * (x1 - x0)
			for c := range sum {
				dst.Pix[y*dst.Stride+x*4+c] = uint8((sum[c] + n/2) / n)
			}
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, dst)
	return b.Bytes(), err
}
