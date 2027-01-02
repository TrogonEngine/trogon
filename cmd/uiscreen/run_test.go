package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// log is what a program has written, from several goroutines.
type log struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *log) wait(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !strings.Contains(l.String(), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("there is no %q in\n%s", want, l)
		}
	}
}

// gameModule makes a module with package hot and a program. The returned function
// changes its main.go.
func gameModule(t *testing.T) (dir string, source func(body string)) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "presentation", "ui", "hot", "hot.go"))
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	write(t, dir, "go.mod", "module game\n\ngo 1.25\n")
	if err := os.Mkdir(filepath.Join(dir, "hot"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "hot"), "hot.go", string(text))
	return dir, func(body string) {
		write(t, dir, "main.go", `package main

import (
	_ "embed"
	"fmt"
	"os"
	"time"

	"game/hot"
)

//go:embed shader.wgsl
var shader string

var _ = hot.Start

func main() {
	fmt.Printf("shader %s with %v\n", shader, os.Args[1:])
	`+body+`
	time.Sleep(time.Hour)
}
`)
	}
}

// play runs the program in dir until the test ends. ended has what run returns.
func play(t *testing.T, dir string, out *log) (ended chan error) {
	t.Helper()
	t.Chdir(dir)
	r := &runner{pkg: ".", args: []string{"-fast"}, every: 20 * time.Millisecond, out: out}
	ended = make(chan error, 1)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(func() {
		stop()
		select {
		case err := <-ended:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(time.Minute):
			t.Errorf("it does not end\n%s", out)
		}
		if _, err := os.Stat(r.temp); !os.IsNotExist(err) {
			t.Errorf("it has left %s", r.temp)
		}
	})
	go func() { ended <- r.run(ctx) }()
	return ended
}

// A changed program starts in place of the old one, one that does not build
// leaves the old one, and the tool ends with the program.
func TestRun(t *testing.T) {
	dir, source := gameModule(t)
	write(t, dir, "shader.wgsl", "red")
	source(`fmt.Println("one")`)
	var out log
	ended := play(t, dir, &out)
	out.wait(t, "shader red with [-fast]\none\n")

	source(`broken`)
	out.wait(t, "undefined: broken")
	out.wait(t, "it does not build. The old program goes on.")
	if n := strings.Count(out.String(), "started"); n != 1 {
		t.Errorf("it was started %d times", n)
	}

	source(`fmt.Println("two")`)
	out.wait(t, "two\n")
	write(t, dir, "shader.wgsl", "blue") // a file in the program
	out.wait(t, "shader blue")

	source(`os.Exit(3)`)
	out.wait(t, "the program ended: exit status 3")
	source(`os.Exit(0)`)
	select {
	case err := <-ended:
		ended <- err // for the end of the test
	case <-time.After(time.Minute):
		t.Fatalf("it goes on after the program\n%s", &out)
	}
}

// hotGame draws frames that count from where the program before was. part is
// in the first of them, and before runs ahead of it.
func hotGame(part, before, options string) string {
	return `h := hot.Start()
	n, quit := 0, false
	h.Load(&n)
	` + before + `
	fmt.Println("` + part + ` from", n)
	h.Serve(hot.Options{Save: func() any { return n }, Quit: func() { quit = true }` + options + `})
	for ; !quit; time.Sleep(time.Millisecond) {
		n++
		h.Frame()
	}
	fmt.Println("` + part + ` ends at", n)
	os.Exit(0)`
}

// A program with package hot takes over from the old one while that one
// draws, with its state of that moment. If it fails before it has drawn, the
// old one goes on.
func TestRunHot(t *testing.T) {
	dir, source := gameModule(t)
	write(t, dir, "shader.wgsl", "red")
	source(hotGame("one", "", ""))
	var out log
	play(t, dir, &out)
	out.wait(t, "one from 0\n")

	source(hotGame("bad", "os.Exit(3)", ""))
	out.wait(t, "the new program ended before it has drawn: exit status 3. The old one goes on.")
	if strings.Contains(out.String(), "ends at") {
		t.Fatalf("the old program has ended\n%s", &out)
	}

	source(hotGame("two", "time.Sleep(50 * time.Millisecond)", ""))
	out.wait(t, "the new program goes on after")
	text := out.String()
	var from, end int
	if _, err := fmt.Sscanf(after(text, "two from"), "two from %d", &from); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Sscanf(after(text, "one ends at"), "one ends at %d", &end); err != nil {
		t.Fatal(err)
	}
	if from == 0 || end <= from {
		t.Errorf("the old program has drawn %d frames, and the new one goes on at %d", end, from)
	}

	// One that is alone starts after the end of the other, with its state.
	source(hotGame("three", "", ", Alone: true"))
	out.wait(t, "three from")
	out.wait(t, "two ends at")
	source(hotGame("four", "", ", Alone: true"))
	out.wait(t, "four from")
	text = out.String()
	if strings.Contains(text, "four from 0") || strings.Index(text, "three ends at") > strings.Index(text, "four from") || !strings.Contains(text, "three ends at") {
		t.Errorf("four did not wait for three\n%s", text)
	}
}

// After a crash, the next program goes on where that one has saved last.
func TestRunAfterCrash(t *testing.T) {
	dir, source := gameModule(t)
	write(t, dir, "shader.wgsl", "red")
	source(strings.Replace(hotGame("one", "", ""), "h.Frame()", `h.Frame()
		if _, err := os.Stat("crash"); err == nil { panic("no more") }`, 1))
	var out log
	play(t, dir, &out)
	out.wait(t, "one from 0\n")
	time.Sleep(saveEvery + 500*time.Millisecond)
	write(t, dir, "crash", "")
	out.wait(t, "the program ended")
	source(hotGame("two", "", ""))
	out.wait(t, "two from")
	if strings.Contains(out.String(), "two from 0") {
		t.Errorf("the state is lost\n%s", &out)
	}
}

func TestRunMistakes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module lib\n\ngo 1.25\n")
	write(t, dir, "lib.go", "package lib\n")
	t.Chdir(dir)
	for _, args := range [][]string{{"run"}, {"run", "."}, {"run", "./nothing"}} {
		if run(args, &strings.Builder{}) == nil {
			t.Errorf("%v runs", args)
		}
	}
}

// What a program is built from counts: also another module of go.work and a
// file in the program, but not its screens.
func TestSources(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"game/ui", "engine/unused"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dir, engine := filepath.Join(root, "game"), filepath.Join(root, "engine")
	write(t, root, "go.work", "go 1.25\n\nuse (\n\t./game\n\t./engine\n)\n")
	write(t, dir, "go.mod", "module game\n\ngo 1.25\n")
	write(t, dir, "main.go", "package main\n\nimport (\n\t\"embed\"\n\t\"engine\"\n)\n\n//go:embed ui\nvar files embed.FS\n\nfunc main() { engine.Run(files) }\n")
	write(t, filepath.Join(dir, "ui"), "a.screen", "Row { }")
	write(t, filepath.Join(dir, "ui"), "a.png", "a")
	write(t, engine, "go.mod", "module engine\n\ngo 1.25\n")
	write(t, engine, "engine.go", "package engine\n\nfunc Run(any) {}\n")
	write(t, filepath.Join(engine, "unused"), "unused.go", "package unused\n")
	t.Setenv("GOWORK", "")
	t.Chdir(dir)
	w, err := sources(t.Context(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir, name, text string
		counts          bool
	}{
		{dir, "main_test.go", "package main", false}, {filepath.Join(dir, "ui"), "a.screen", "Column { }", false},
		{filepath.Join(engine, "unused"), "unused.go", "package unused // changed", false},
		{filepath.Join(dir, "ui"), "a.png", "another", true}, {engine, "engine.go", "package engine\n\nfunc Run(a any) {}\n", true},
		{engine, "more.go", "package engine", true}, {dir, "go.mod", "module game\n\ngo 1.26\n", true}, {root, "go.work", "go 1.26\n", true},
	} {
		before := w.stamp()
		write(t, c.dir, c.name, c.text)
		if (w.stamp() != before) != c.counts {
			t.Errorf("a change of %s counts: %v", c.name, !c.counts)
		}
	}
}

// after returns text from the first word on, or nothing if word is not there.
func after(text, word string) string {
	if i := strings.Index(text, word); i >= 0 {
		return text[i:]
	}
	return ""
}
