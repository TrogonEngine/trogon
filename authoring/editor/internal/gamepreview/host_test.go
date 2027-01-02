package gamepreview

import (
	"fmt"
	"go/version"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Build in a disposable module, including with the published module cache
// read-only. Resolve the same workspace members as the enclosing test.
func fixture(t *testing.T) string {
	t.Helper()
	modules, err := exec.Command("go", "list", "-m", "-f", "{{.GoVersion}} {{.Dir}}").Output()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// go.work must meet the minimum version of every workspace member.
	minimum, uses := "1.27.0", "use .\n"
	for m := range strings.Lines(string(modules)) {
		v, path, ok := strings.Cut(strings.TrimSuffix(m, "\n"), " ")
		if !ok || path == "" {
			t.Fatalf("unexpected module: %q", m)
		}
		if version.Compare("go"+v, "go"+minimum) > 0 {
			minimum = v
		}
		uses += fmt.Sprintf("use %q\n", path)
	}
	work := "go " + minimum + "\n" + uses
	for file, data := range map[string]string{"go.mod": "module preview.test/game\n\ngo 1.27.0\n", "go.work": work} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", filepath.Join(dir, "go.work"))
	return dir
}

const source = `package main
import (
 "image"
 "os"
 "strconv"
 "github.com/trogonengine/trogon/foundation/core"
 "github.com/trogonengine/trogon/authoring/editor/preview"
)
type game struct{core.BasePlugin}
func(game)ID()string{return "test.game"}
func(game)Shutdown(*core.App)error{return os.WriteFile("stopped-"+strconv.Itoa(os.Getpid()),[]byte(os.Getenv("TROGON_SCENE")),0600)}
func main(){
 println("loaded the level")
 a:=core.NewApp(game{})
 if err:=preview.Run(a,func(img *image.RGBA)error{
 img.Pix[0]=11
 if a.Input().Snapshot().Down(core.DeviceKeyboard,4){img.Pix[1]=55}else{img.Pix[1]=0}
 if a.Input().Snapshot().Down(core.DeviceKeyboard,5){panic("child crash")}
 if a.Input().Snapshot().Down(core.DeviceKeyboard,6){a.RequestQuit()}
 return nil
 });err!=nil{panic(err)}
}
`

// syncLog keeps what games say while they run.
type syncLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *syncLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func waitLog(t *testing.T, l *syncLog, want string) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		l.mu.Lock()
		text := l.text.String()
		l.mu.Unlock()
		if strings.Contains(text, want) {
			return
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("no %q in the log: %s", want, text)
		}
	}
}

// A game may load its level for longer than a frame can take.
func TestSlowStart(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a slow game")
	}
	dir := fixture(t)
	slow := strings.Replace(source, " a:=core", " time.Sleep(3500*time.Millisecond)\n a:=core", 1)
	slow = strings.Replace(slow, ` "strconv"`, " \"strconv\"\n \"time\"", 1)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(slow), 0600); err != nil {
		t.Fatal(err)
	}
	g, img, _, err := launch(t.Context(), Config{Dir: dir, Project: t.TempDir()}, image.Pt(32, 24))
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if img.Pix[0] != 11 {
		t.Fatal(img.Pix[:4])
	}
}

// A game may also take long for a later frame, as when it loads the next
// level or stands at a breakpoint. Only Stop or a new build ends it.
func TestSlowFrame(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a slow game")
	}
	dir, project := fixture(t), t.TempDir()
	// The game waits in a frame until the test makes the file "go".
	slow := strings.Replace(source, "{panic(\"child crash\")}", "{for{if _,err:=os.Stat(\"go\");err==nil{break};time.Sleep(time.Millisecond)}}", 1)
	slow = strings.Replace(slow, ` "strconv"`, " \"strconv\"\n \"time\"", 1)
	main := filepath.Join(dir, "main.go")
	if err := os.WriteFile(main, []byte(slow), 0600); err != nil {
		t.Fatal(err)
	}
	size := image.Pt(32, 24)
	h, err := Start(t.Context(), Config{Dir: dir, Project: project}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	wait := func(label string, match func(Status, *image.RGBA) bool) Status {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			s, img := h.Poll(size, nil)
			if s.Problem != "" || time.Now().After(end) {
				t.Fatalf("%s: %+v", label, s)
			}
			if match(s, img) {
				return s
			}
		}
	}
	first := wait("start", func(s Status, i *image.RGBA) bool { return i != nil })
	hang := func() {
		t.Helper()
		h.Input(core.InputEvent{Kind: core.InputPress, Code: 5})
		wait("busy", func(s Status, _ *image.RGBA) bool { return s.Busy && strings.Contains(s.String(), "busy") })
		h.Input(core.InputEvent{Kind: core.InputRelease, Code: 5})
	}
	hang()
	long := time.Now().Add(2 * time.Second)
	wait("still busy", func(s Status, _ *image.RGBA) bool { return s.PID == first.PID && time.Now().After(long) })
	if err := os.WriteFile(filepath.Join(project, "go"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if s := wait("goes on", func(s Status, i *image.RGBA) bool { return i != nil && !s.Busy }); s.PID != first.PID {
		t.Fatalf("another game: %+v", s)
	}
	if err := os.Remove(filepath.Join(project, "go")); err != nil {
		t.Fatal(err)
	}
	hang()
	if err := os.WriteFile(main, []byte(strings.Replace(slow, "=11", "=22", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	wait("a new build", func(s Status, i *image.RGBA) bool { return s.PID != first.PID && i != nil && i.Pix[0] == 22 && !s.Busy })
	hang()
	if err := h.Close(); err != nil {
		t.Fatal("a busy game does not stop: ", err)
	}
}

func TestLiveBuild(t *testing.T) {
	dir := fixture(t)
	project := t.TempDir()
	save := func(data string) {
		t.Helper()
		path := filepath.Join(dir, "main.go")
		if err := os.WriteFile(path+".tmp", []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	save(source)
	size := image.Pt(32, 24)
	var log syncLog
	cfg := Config{Dir: dir, Project: project, Scene: "example.scene", GameLog: func() io.Writer { return &log }}
	if runtime.GOOS == "linux" {
		cfg.MaxMemoryBytes = 2 << 30
	}
	h, err := Start(t.Context(), cfg, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var previous *image.RGBA
	wait := func(label string, match func(Status, *image.RGBA) bool) Status {
		t.Helper()
		start := time.Now()
		for {
			s, img := h.Poll(size, previous)
			if img != nil {
				previous = img
			}
			if match(s, img) {
				t.Logf("%s in %v · %s", label, time.Since(start).Round(time.Millisecond), s.String())
				return s
			}
			if time.Since(start) > 30*time.Second {
				t.Fatalf("%s timed out: %+v", label, s)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	first := wait("start", func(s Status, i *image.RGBA) bool { return s.PID != 0 && i != nil && i.Pix[0] == 11 })
	save("package main\ninvalid")
	wait("compiler error", func(s Status, i *image.RGBA) bool {
		return s.PID == first.PID && strings.Contains(s.Problem, "build failed")
	})
	size = image.Pt(51, 38)
	h.Input(core.InputEvent{Kind: core.InputPress, Code: 4})
	wait("old game still interactive", func(s Status, i *image.RGBA) bool {
		return s.PID == first.PID && i != nil && i.Rect.Size() == size && i.Pix[1] == 55
	})
	save("package main\nfunc main(){panic(\"bad init\")}")
	wait("rejected candidate", func(s Status, i *image.RGBA) bool {
		return s.PID == first.PID && strings.Contains(s.Problem, "bad init") && i != nil
	})
	save("package main\nimport \"time\"\nfunc main(){println(\"loading\"); time.Sleep(time.Hour)}")
	waitLog(t, &log, "loading")
	if s := wait("hung candidate", func(s Status, i *image.RGBA) bool { return i != nil && i.Pix[1] == 55 }); s.PID != first.PID || !s.Building {
		t.Fatalf("the old game must go on: %+v", s)
	}
	save(strings.Replace(source, "=11", "=22", 1))
	second := wait("live swap", func(s Status, i *image.RGBA) bool {
		return s.PID != first.PID && s.PID != 0 && i != nil && i.Pix[0] == 22 && i.Pix[1] == 55
	})
	h.Input(core.InputEvent{Kind: core.InputPress, Code: 5})
	wait("crash contained", func(s Status, i *image.RGBA) bool {
		return s.PID == 0 && strings.HasPrefix(s.Problem, "game stopped: panic: child crash")
	})
	h.Input(core.InputEvent{Kind: core.InputReset})
	save(source)
	last := wait("recovered", func(s Status, i *image.RGBA) bool {
		return s.PID != 0 && s.PID != second.PID && i != nil && i.Pix[0] == 11
	})
	h.Input(core.InputEvent{Kind: core.InputPress, Code: 6})
	if s := wait("quit", func(s Status, i *image.RGBA) bool { return s.PID == 0 }); !s.Ended || s.Problem != "" {
		t.Fatalf("a game may quit: %+v", s)
	}
	save(strings.Replace(source, "=11", "=33", 1))
	last = wait("again", func(s Status, i *image.RGBA) bool { return s.PID != 0 && !s.Ended && i != nil && i.Pix[0] == 33 })
	if err := h.Close(); err != nil || !h.Done() {
		t.Fatal(err)
	}
	for _, pid := range []int{first.PID, last.PID} {
		b, err := os.ReadFile(filepath.Join(project, fmt.Sprintf("stopped-%d", pid)))
		if err != nil || string(b) != "example.scene" {
			t.Fatalf("Shutdown pid %d: %q %v", pid, b, err)
		}
	}
}
