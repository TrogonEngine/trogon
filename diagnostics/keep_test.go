package diagnostics

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// While the files cannot be moved the log goes on past its cap, tries again
// now and then, and rotates once it can.
func TestLogFileKeepsLinesWhenItCannotRotate(t *testing.T) {
	dir := t.TempDir()
	inWay := filepath.Join(dir, "game.1.log")
	if err := os.MkdirAll(filepath.Join(inWay, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := OpenLogFile(dir, "game", 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var want strings.Builder
	write := func(i int) {
		t.Helper()
		line := fmt.Sprintf("line %03d\n", i)
		want.WriteString(line)
		if n, err := l.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("line %d: %d, %v", i, n, err)
		}
	}
	for i := range 50 {
		write(i)
	}
	if got, err := os.ReadFile(l.Path()); err != nil || string(got) != want.String() {
		t.Fatalf("the log has %d bytes, want %d (%v)", len(got), want.Len(), err)
	}
	if err := os.RemoveAll(inWay); err != nil {
		t.Fatal(err)
	}
	write(50)
	write(51)
	if st, err := os.Stat(l.Path()); err != nil || st.Size() > 100 {
		t.Errorf("it did not rotate when it could: %v, %v", st, err)
	}
	if got := string(l.Tail(1 << 20)); got != want.String() {
		t.Errorf("lines were lost: %q", got)
	}
}

// The report directory keeps the newest hitch reports of all runs, with their
// traces, and nothing else goes.
func TestOldHitchReportsAreRemoved(t *testing.T) {
	cfg := quietConfig(t)
	cfg.MaxHitchReports = 3
	p := NewPlugin(cfg)
	others := []string{"hang-20200101-000000.000-f1-p1.json", "hitch-notes.json", "hitch-20200101-000000.000-f1-p1.txt"}
	for _, name := range others {
		if err := writeFile(filepath.Join(cfg.Dir, name), nil); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	report := func(day int) string {
		t.Helper()
		job := hitchJob{frame: 7, at: at.AddDate(0, 0, day)}
		if err := writeFile(filepath.Join(cfg.Dir, reportBase("hitch", job.at, job.frame)+".trace"), nil); err != nil {
			t.Fatal(err)
		}
		path, _, err := p.writeHitch(job)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(filepath.Base(path), ".json")
	}
	var bases []string
	for day := range 6 {
		bases = append(bases, report(day))
	}
	check := func(kept ...string) {
		t.Helper()
		want := slices.Clone(others)
		for _, base := range kept {
			want = append(want, base+".json", base+".trace")
		}
		slices.Sort(want)
		entries, err := os.ReadDir(cfg.Dir)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e.Name())
		}
		if !slices.Equal(got, want) {
			t.Errorf("the directory has %q, want %q", got, want)
		}
	}
	check(bases[3:]...)
	check(append(bases[4:], report(-1))...) // the clock went back
}
