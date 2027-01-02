// Command assetbake checks audio loudness, describes sound files in numbers
// ("assetbake scan"), prefilters an HDR sky for
// rendering, or bakes an asset tree into a release pak ("assetbake pak").
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"

	audio "github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) != 0 && args[0] == "sky" {
		return bakeSky(args[1:], out)
	}
	if len(args) != 0 && args[0] == "pak" {
		return bakePak(args[1:], out)
	}
	if len(args) != 0 && args[0] == "scan" {
		return scan(args[1:], out)
	}
	fs := flag.NewFlagSet("assetbake", flag.ContinueOnError)
	bus := fs.String("bus", "", "music, voice, sfx or ui")
	target := fs.Float64("target-lufs", math.NaN(), "integrated loudness target for the selected bus")
	tolerance := fs.Float64("tolerance-lu", 2, "maximum deviation in LU")
	profilePath := fs.String("profile", "", "delivery profile JSON file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !validBus(*bus) {
		return fmt.Errorf("select -bus music, voice, sfx or ui")
	}
	if *profilePath != "" {
		overrides := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "target-lufs" || f.Name == "tolerance-lu" {
				overrides = true
			}
		})
		if overrides {
			return errors.New("select either a profile or explicit loudness settings")
		}
		p, err := loadProfile(*profilePath, "")
		if err != nil {
			return err
		}
		rule, ok := p.Audio[*bus]
		if !ok {
			return fmt.Errorf("profile has no audio rule for %s", *bus)
		}
		*target, *tolerance = *rule.Target, *rule.Tolerance
	}
	if !validLevel(*target) || !validLevel(*tolerance) || *tolerance < 0 || fs.NArg() == 0 {
		return fmt.Errorf("provide a finite target, nonnegative tolerance and at least one WAV or Ogg Vorbis file")
	}
	enc := json.NewEncoder(out)
	failed := 0
	for _, path := range fs.Args() {
		level, err := measure(path)
		row := map[string]any{"path": path, "bus": *bus, "target_lufs": *target, "tolerance_lu": *tolerance, "importer": "audio", "element": *bus, "status": "within"}
		if err != nil {
			row["status"] = "invalid"
			row["error"] = err.Error()
			row["action"] = "Check the stream format and duration, then export again."
		} else {
			delta := level - *target
			row["integrated_lufs"], row["delta_lu"] = level, delta
			if math.Abs(delta) > *tolerance {
				row["status"] = "above"
				if delta < 0 {
					row["status"] = "below"
				}
				row["action"] = fmt.Sprintf("Adjust gain by %+.2f dB and measure again.", -delta)
				err = fmt.Errorf("outside ±%g LU", *tolerance)
				row["error"] = err.Error()
			}
		}
		if err != nil {
			failed++
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d audio files failed", failed, fs.NArg())
	}
	return nil
}

func measure(path string) (float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	const limit = 128 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return 0, errors.New("expected a regular audio file up to 128 MiB")
	}
	var sig [4]byte
	if n, _ := f.ReadAt(sig[:], 0); n == len(sig) && string(sig[:]) == "OggS" {
		r := &io.LimitedReader{R: f, N: limit + 1}
		level, err := measureVorbis(r)
		if r.N == 0 {
			return 0, errors.New("Ogg file grew beyond 128 MiB")
		}
		return level, err
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return 0, err
	}
	if len(b) > limit {
		return 0, errors.New("WAV file grew beyond 128 MiB")
	}
	clip, err := bake.DecodeWAV(b, 0, 0)
	if err != nil {
		return 0, err
	}
	return audioscan.IntegratedLUFS(clip)
}

// Measure exactly one pass at the native rate, before any mixer fades,
// resampling, ducking or loop points.
func measureVorbis(r io.Reader) (float64, error) {
	ctx := context.Background()
	format, decode, err := audio.NewVorbisDecoder(ctx, r, 0, 0)
	if err != nil {
		return 0, err
	}
	meter, err := audioscan.NewLoudnessMeter(format)
	if err != nil {
		return 0, err
	}
	var pcm [4096]float32
	for {
		n, err := decode(ctx, pcm[:])
		if err != nil && err != io.EOF {
			return 0, err
		}
		if e := meter.Add(pcm[:n]); e != nil {
			return 0, e
		}
		if err == io.EOF {
			// An Ogg asset contains one logical stream. Do not silently
			// report the first movement of a chained or corrupt file.
			var extra [1]byte
			if n, readErr := r.Read(extra[:]); n != 0 || readErr != io.EOF {
				if readErr != nil && readErr != io.EOF {
					return 0, readErr
				}
				return 0, errors.New("trailing data after Vorbis stream")
			}
			return meter.Integrated()
		}
		if n == 0 {
			return 0, io.ErrNoProgress
		}
	}
}
