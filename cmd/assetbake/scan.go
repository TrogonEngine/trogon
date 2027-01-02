package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/internal/audiofile"
)

// scan writes one JSON object per sound file, for someone who cannot listen.
func scan(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("assetbake scan", flag.ContinueOnError)
	buckets := fs.Int("buckets", 0, "rows of the timeline, 30 by default")
	rows := fs.Int("rows", 0, "most rows of each list, 100 by default")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("name at least one WAV or Ogg Vorbis file")
	}
	enc := json.NewEncoder(out)
	for _, path := range fs.Args() {
		facts, err := scanFile(path, audioscan.View{Rows: *rows, Buckets: *buckets})
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := enc.Encode(struct {
			Path     string          `json:"path"`
			TickRate int             `json:"tick_rate"`
			Clip     audioscan.Facts `json:"clip"`
		}{path, audioscan.ClipTickRate, facts}); err != nil {
			return err
		}
	}
	return nil
}

func scanFile(path string, v audioscan.View) (audioscan.Facts, error) {
	f, err := os.Open(path)
	if err != nil {
		return audioscan.Facts{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, audiofile.MaxBytes+1))
	if err != nil {
		return audioscan.Facts{}, err
	}
	clip, err := audiofile.Decode(context.Background(), data)
	if err != nil {
		return audioscan.Facts{}, err
	}
	return audioscan.ScanClip(clip, audioscan.ClipTickRate, v)
}
