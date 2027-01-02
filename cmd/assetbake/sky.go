package main

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake/ibl"
)

// bakeSky also supports bootstrap builds without a full asset manifest.
// It writes exactly the contents of the HDR importer's blob.
func bakeSky(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sky", flag.ContinueOnError)
	dst := fs.String("out", "", "destination .ibl file")
	size := fs.Uint("size", 64, "face size in texels, power of two from 8 through 256")
	check := fs.Bool("check", false, "compare the bake against the existing output without writing")
	fs.SetOutput(out)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.EqualFold(filepath.Ext(*dst), ".ibl") || !strings.EqualFold(filepath.Ext(fs.Arg(0)), ".hdr") {
		return fmt.Errorf("usage: assetbake sky [-check] [-size 64] -out sky.ibl sky.hdr")
	}
	if *size < 8 || *size > 256 || *size&(*size-1) != 0 {
		return fmt.Errorf("invalid cubemap face size %d", *size)
	}
	src := fs.Arg(0)
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	const limit = 128 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return fmt.Errorf("%s: expected a regular HDR file up to 128 MiB", src)
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	f.Close()
	if err != nil {
		return err
	}
	if len(data) > limit {
		return fmt.Errorf("%s: oversized HDR input", src)
	}
	sky, err := ibl.Bake(data, uint32(*size))
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	blob, err := sky.MarshalBinary()
	if err != nil {
		return err
	}
	if *check {
		old, err := os.Open(*dst)
		if err != nil {
			return err
		}
		defer old.Close()
		b, err := io.ReadAll(io.LimitReader(old, int64(len(blob))+1))
		if err != nil {
			return err
		}
		if !bytes.Equal(b, blob) {
			return fmt.Errorf("%s: different from sky bake", *dst)
		}
	} else if err := publishSky(*dst, blob); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s %dx%d, %d levels, %d bytes, sha256 %x\n", *dst, *size, *size, len(sky.Specular), len(blob), sha256.Sum256(blob))
	return err
}

func publishSky(dst string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".sky-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceFile(tmp.Name(), dst)
}
