package playtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func sampleSuite() Suite[int] {
	return Suite[int]{
		Parse: func(r io.Reader) (int, error) {
			data, err := io.ReadAll(r)
			if err != nil {
				return 0, err
			}
			var n int
			if err := json.Unmarshal(data, &n); err != nil {
				return 0, fmt.Errorf("malformed %q", data)
			}
			return n, nil
		},
		Simulate: func(_ context.Context, n int, c *Case) error {
			c.Step = 1
			c.Action = "Advance"
			if n < 0 {
				return errors.New("negative tick count")
			}
			c.Tick = uint64(n)
			return nil
		},
	}
}

func TestBaselineThenFault(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "bad.json", "secret")
	write(t, dir, "failed.json", "-2")
	write(t, dir, "ok.json", "42\n")
	write(t, dir, "ignore.txt", "")
	if err := os.Mkdir(filepath.Join(dir, "folder.json"), 0700); err != nil {
		t.Fatal(err)
	}
	names, err := Files(dir)
	if err != nil || !slices.Equal(names, []string{"bad", "failed", "ok"}) {
		t.Fatal(names, err)
	}
	s := sampleSuite()
	simulate := s.Simulate
	s.Simulate = func(ctx context.Context, n int, c *Case) error {
		if c.Name == "ok" {
			// Changing the file during simulation must not change the
			// scenario passed to the fault check.
			write(t, dir, "ok.json", "77")
		}
		return simulate(ctx, n, c)
	}
	calls := 0
	s.CheckFault = func(_ context.Context, n int) Fault {
		calls++
		if n != 42 {
			t.Fatalf("mutation of failed scenario %d", n)
		}
		return Fault{Status: Detected, Step: 2, Predicate: "door-open"}
	}
	seen := 0
	err = s.Run(t.Context(), dir, names, func(c Case, f *Fault) {
		if c.Name != names[seen] || f == nil {
			t.Fatalf("unexpected result %+v, %+v", c, f)
		}
		seen++
		var decoded Case
		if json.Unmarshal([]byte(c.Evidence()), &decoded) != nil || decoded != c {
			t.Fatalf("invalid evidence %q", c.Evidence())
		}
		switch c.Name {
		case "bad":
			if c.Step != 0 || c.ScenarioHash != "" || c.Failure == "" || strings.Contains(c.Evidence(), "secret") || f.Status != Skipped {
				t.Fatal(c, f)
			}
		case "failed":
			if c.Step != 1 || c.Failure != "negative tick count" || c.ScenarioHash == "" || f.Status != Skipped {
				t.Fatal(c, f)
			}
		case "ok":
			if c.Tick != 42 || c.ScenarioHash != fmt.Sprintf("%x", sha256.Sum256([]byte("42\n"))) || c.Failure != "" || f.Status != Detected || f.Predicate != "door-open" {
				t.Fatal(c, f)
			}
		}
	})
	if err != nil || calls != 1 || seen != 3 {
		t.Fatal(err, calls, seen)
	}
}

func TestFilesSortsStems(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "door-2.json", "3")
	write(t, dir, "door.json", "1")
	names, err := Files(dir)
	if err != nil || !slices.Equal(names, []string{"door", "door-2"}) {
		t.Fatal(names, err)
	}
}

func TestInvalidFaultStatusFails(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ok.json", "1")
	s := sampleSuite()
	s.CheckFault = func(context.Context, int) Fault { return Fault{} }
	var got *Fault
	err := s.Run(t.Context(), dir, []string{"ok"}, func(_ Case, f *Fault) { got = f })
	if err != nil || got == nil || got.Status != Failed || got.Detail == "" {
		t.Fatal(err, got)
	}
}

func TestInvalidNamesBeforeSimulation(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ok.json", "1")
	s := sampleSuite()
	s.Simulate = func(context.Context, int, *Case) error { t.Fatal("invalid request started simulation"); return nil }
	for _, name := range []string{"", ".", "..", "a/b", "a\\b", "test\x00path"} {
		if err := s.Run(t.Context(), dir, []string{"ok", name}, func(Case, *Fault) {}); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}

func TestInputBounds(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "limit.json", "1"+strings.Repeat(" ", (1<<20)-1))
	write(t, dir, "large.json", "1"+strings.Repeat(" ", 1<<20))
	names := []string{"large", "missing", "limit", "limit"}
	if err := os.Symlink("limit.json", filepath.Join(dir, "link.json")); err == nil {
		names = append(names, "link")
		got, err := Files(dir)
		if err != nil || slices.Contains(got, "link") {
			t.Fatal(got, err)
		}
	}
	seen := 0
	err := sampleSuite().Run(t.Context(), dir, names, func(c Case, f *Fault) {
		if f != nil || c.Name != names[seen] || (c.Name == "limit") != (c.Failure == "") {
			t.Fatal(c, f)
		}
		seen++
	})
	if err != nil || seen != len(names) {
		t.Fatal(err, seen)
	}
}

func TestCancelDuringSimulation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	write(t, dir, "ok.json", "42")
	s := sampleSuite()
	s.Simulate = func(context.Context, int, *Case) error { cancel(); return nil }
	s.CheckFault = func(context.Context, int) Fault { t.Fatal("mutated after cancellation"); return Fault{} }
	err := s.Run(ctx, dir, []string{"ok"}, func(Case, *Fault) { t.Fatal("reported cancelled case") })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
