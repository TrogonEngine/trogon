package studio

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
)

func (e *studio) speech() {
	s := &sheet{name: "speech", title: "Synthesize speech", note: "Uses eSpeak NG locally. Select a different voice by prefixing the line with [voice].", ask: "[en] Welcome", done: "Import WAV"}
	s.enter = func(line string) error {
		dir, err := e.authorDir()
		if err != nil {
			return err
		}
		voice := "en"
		if v, rest, ok := strings.Cut(line, "]"); ok && strings.HasPrefix(v, "[") {
			voice, line = v[1:], rest
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		data, err := bake.SpeechWAV(ctx, line, voice, 0)
		if err != nil {
			return err
		}
		file := filepath.Join(dir, "speech.wav")
		if err := core.WriteFileAtomic(file, data); err != nil {
			return err
		}
		e.importArt(file)
		return nil
	}
	e.showSheet(s)
}
