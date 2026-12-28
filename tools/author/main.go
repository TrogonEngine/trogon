// Command trogon-author converts source art and runs Lua tools away from
// Studio's main process. No file is modified until conversion succeeds.
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hajimehoshi/go-mp3"
	"github.com/mewkiz/flac"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"github.com/trogonengine/trogon/tools/author/script"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: trogon-author INPUT OUTPUT or trogon-author lua SCRIPT")
	}
	if args[0] == "lua" {
		var points [][3]float64
		if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&points); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		p, err := script.Load(ctx, args[1])
		if err != nil {
			return err
		}
		defer p.Close()
		for i, point := range points {
			points[i], err = p.Call(ctx, "move", point, float64(i+1))
			if err != nil {
				return err
			}
		}
		return json.NewEncoder(os.Stdout).Encode(points)
	}
	in, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 128<<20 {
		return errors.New("import needs a regular file up to 128 MiB")
	}
	var out bytes.Buffer
	switch ext := strings.ToLower(filepath.Ext(args[0])); ext {
	case ".mp3", ".flac":
		err = audio(in, ext, &out)
	case ".svg":
		err = svg(in, &out)
	case ".fbx", ".obj":
		err = model(in, ext, &out)
	default:
		return errors.New("unsupported file extension")
	}
	if err != nil {
		return err
	}
	f, err := os.OpenFile(args[1], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = out.WriteTo(f)
	err = errors.Join(err, f.Close())
	if err != nil {
		os.Remove(args[1])
	}
	return err
}

func svg(in io.Reader, out io.Writer) error {
	icon, err := oksvg.ReadIconStream(in, oksvg.StrictErrorMode)
	if err != nil {
		return err
	}
	w, h := int(math.Ceil(icon.ViewBox.W)), int(math.Ceil(icon.ViewBox.H))
	if w < 1 || h < 1 || w > 8192 || h > 8192 || w*h > 16777216 {
		return errors.New("set SVG viewBox within 16 megapixels")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	icon.SetTarget(0, 0, float64(w), float64(h))
	icon.Draw(rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, img, img.Bounds())), 1)
	return png.Encode(out, img)
}

func audio(in io.Reader, ext string, out io.Writer) error {
	var pcm bytes.Buffer
	const maxBytes = 128 << 20
	var rate, channels int
	if ext == ".mp3" {
		d, err := mp3.NewDecoder(in)
		if err != nil {
			return err
		}
		rate, channels = d.SampleRate(), 2
		if _, err = io.Copy(&pcm, io.LimitReader(d, maxBytes+1)); err != nil {
			return err
		}
	} else {
		d, err := flac.New(in)
		if err != nil {
			return err
		}
		rate, channels = int(d.Info.SampleRate), int(d.Info.NChannels)
		if channels < 1 || channels > 2 {
			return errors.New("FLAC must be mono or stereo")
		}
		for pcm.Len() <= maxBytes {
			f, err := d.ParseNext()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if len(f.Subframes) != channels {
				return errors.New("channel count changed")
			}
			for i := range f.Subframes[0].Samples {
				for _, ch := range f.Subframes {
					sample := int16((ch.Samples[i] << (32 - d.Info.BitsPerSample)) >> 16)
					pcm.WriteByte(byte(sample))
					pcm.WriteByte(byte(sample >> 8))
				}
			}
		}
	}
	if pcm.Len() == 0 || pcm.Len() > maxBytes || rate < 1 {
		return errors.New("invalid or oversized audio")
	}
	h := []byte("RIFF....WAVEfmt ....................data....")
	le := binary.LittleEndian
	le.PutUint32(h[4:], uint32(36+pcm.Len()))
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], uint16(channels))
	le.PutUint32(h[24:], uint32(rate))
	le.PutUint32(h[28:], uint32(rate*channels*2))
	le.PutUint16(h[32:], uint16(channels*2))
	le.PutUint16(h[34:], 16)
	le.PutUint32(h[40:], uint32(pcm.Len()))
	if _, err := out.Write(h); err != nil {
		return err
	}
	_, err := pcm.WriteTo(out)
	return err
}
