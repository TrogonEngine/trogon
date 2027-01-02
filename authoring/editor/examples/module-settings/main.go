// Command module-settings exercises texture residency and mixer priorities
// without opening a window or sound output. Only -detect-device probes a GPU.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"os"
	"runtime"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

type report struct {
	source           string
	budget, resident uint64
	dropped          int
}

func measure(cfg render.Config, resolved launch.DeviceReport) (result report, err error) {
	result.source = resolved.Fields["render.memory/ceiling_mib"].Source
	cfg.Logger = slog.New(slog.DiscardHandler)
	dev := null.New(null.Config{})
	defer func() { err = errors.Join(err, dev.Close()) }()
	r, err := render.New(dev, cfg)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	tex := gfx.TextureData{Label: "checker", Width: 1024, Height: 1024, Format: gfx.FormatRGBA8Unorm}
	for level := range gfx.MipCount(tex.Width, tex.Height) {
		w, h := gfx.MipSize(tex.Width, tex.Height, level)
		tex.Mips = append(tex.Mips, make([]byte, w*h*4))
	}
	start := r.Stats().Memory.Live[gfx.MemTexture]
	for range 8 {
		if _, err := r.UploadTexture(&tex); err != nil {
			return result, err
		}
	}
	stats := r.Stats().Memory
	result.budget = stats.Budget
	result.resident = stats.Live[gfx.MemTexture] - start
	result.dropped = int(stats.DroppedMips)
	return result, nil
}

func main() {
	root := flag.String("project", "examples/module-settings", "project directory")
	profile := flag.String("profile", "", "named setup")
	target := flag.String("target", runtime.GOOS, "target OS")
	var playerFlags launch.PlayerFlags
	playerFlags.Register(flag.CommandLine)
	configReport := flag.Bool("config-report", false, "print resolved settings without running the workload")
	flag.Parse()
	f, err := project.ReadProfile(*root, *profile)
	if err != nil {
		log.Fatal(err)
	}
	cfg, resolved, err := playerFlags.Resolve(f.Values, *target)
	if err != nil {
		log.Fatal(err)
	}
	if *configReport {
		if err := json.NewEncoder(os.Stdout).Encode(resolved); err != nil {
			log.Fatal(err)
		}
		return
	}
	r, err := measure(cfg, resolved)
	if err != nil {
		log.Fatal(err)
	}
	mix, err := measureAudio(resolved.Audio)
	if err != nil {
		log.Fatal(err)
	}
	if resolved.DeviceProfile != "" {
		fmt.Printf("device=%s ", resolved.DeviceProfile)
	}
	fmt.Printf("ceiling source=%q budget_bytes=%d texture_bytes=%d dropped_mips=%d\n", r.source, r.budget, r.resident, r.dropped)
	fmt.Printf("voice source=%q limit=%d mixed=%d submitted=%d priority_audible=%t lowest_audible=%t rate_hz=%d channels=%d\n",
		resolved.Fields["audio.mixer/voices"].Source, resolved.Audio.Voices, mix.Mixed, mix.Submitted,
		mix.PriorityAudible, mix.LowAudible, resolved.Audio.SampleRate, resolved.Audio.Channels)
}
