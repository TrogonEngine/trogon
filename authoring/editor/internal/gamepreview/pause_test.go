package gamepreview

import (
	"bytes"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const ticking = `package main
import (
 "fmt"
 "image"
 "os"
 "github.com/trogonengine/trogon/foundation/core"
 "github.com/trogonengine/trogon/authoring/editor/preview"
)
type game struct{core.BasePlugin; ticks,frames int}
func(*game)ID()string{return "test.ticks"}
func(g *game)Build(a *core.App)error{return a.AddSystem(core.FixedUpdate,core.System{Name:"test.tick",Run:func(*core.SystemCtx){g.ticks++}})}
func main(){
 g:=&game{}
 fmt.Fprintln(os.Stderr,"hello from the game")
 if err:=preview.Run(core.NewApp(g),func(img *image.RGBA)error{
 g.frames++
 img.Pix[0],img.Pix[1]=byte(g.ticks),byte(g.ticks>>8)
 img.Pix[2],img.Pix[4]=byte(g.frames),byte(g.frames>>8)
 return nil
 });err!=nil{panic(err)}
}
`

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestPauseLiveGame(t *testing.T) {
	dir := fixture(t)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(ticking), 0600); err != nil {
		t.Fatal(err)
	}
	var log safeBuffer
	size := image.Pt(16, 8)
	h, err := Start(t.Context(), Config{Dir: dir, Project: t.TempDir(), GameLog: func() io.Writer { return &log }}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var last *image.RGBA
	poll := func(d time.Duration) (ticks, frames int) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, img := h.Poll(size, last); img != nil {
				last = img
			}
		}
		if last == nil {
			return 0, 0
		}
		return int(last.Pix[0]) | int(last.Pix[1])<<8, int(last.Pix[2]) | int(last.Pix[4])<<8
	}
	for end := time.Now().Add(30 * time.Second); last == nil; {
		if poll(5 * time.Millisecond); time.Now().After(end) {
			t.Fatal("no frame")
		}
	}
	h.Step() // does nothing while it runs
	h.Pause(true)
	ticks, frames := poll(200 * time.Millisecond)
	if n, f := poll(700 * time.Millisecond); n != ticks || f != frames {
		t.Fatal("ran while paused", ticks, n)
	}
	h.Step()
	n, f := poll(300 * time.Millisecond)
	if f != frames+1 || n < ticks || n > ticks+2 {
		t.Fatal("one step", frames, f, ticks, n)
	}
	h.Pause(false)
	// The pause of more than a second is not time that passed in the game.
	n2, f2 := poll(100 * time.Millisecond)
	if n2 <= n || n2-n > f2-f+15 {
		t.Fatal("caught up with the pause", n2-n, f2-f)
	}
	// Slow motion gives the game a part of the time that passes.
	h.Slow(4)
	n3, _ := poll(100 * time.Millisecond)
	start := time.Now()
	n4, _ := poll(time.Second)
	if most := int(time.Since(start).Seconds()*60)/4 + 4; n4 <= n3 || n4-n3 > most {
		t.Fatal("quarter speed", n4-n3, most)
	}
	if !strings.Contains(log.String(), "hello from the game") {
		t.Fatal("the log lost the game's output", log.String())
	}
}
