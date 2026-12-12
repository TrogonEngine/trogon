// Command upstream checks the local review calendar. It never contacts a forge.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	data, err := os.ReadFile("docs/upstream/README.md")
	if err == nil {
		err = check(string(data), time.Now().Format(time.DateOnly), os.Stderr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func check(data, today string, out io.Writer) error {
	seen := map[string]bool{}
	current := ""
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "Current milestone: ") {
			current = strings.TrimPrefix(line, "Current milestone: ")
		}
		if !strings.HasPrefix(line, "| U") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 10 {
			return fmt.Errorf("invalid upstream row %q", line)
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		id, wp, state := f[1], f[2], f[3]
		if seen[id] {
			return fmt.Errorf("duplicate upstream entry %s", id)
		}
		seen[id] = true
		dates := map[int]time.Time{}
		for i := 4; i <= 7; i++ {
			if f[i] == "-" {
				continue
			}
			t, err := time.Parse(time.DateOnly, f[i])
			if err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
			dates[i] = t
		}
		warn := func(msg string) { fmt.Fprintf(out, "warning: %s (%s) %s\n", id, wp, msg) }
		switch state {
		case "done", "deferred":
			continue
		case "planned", "draft", "filed", "carried":
		default:
			return fmt.Errorf("%s: unknown state %q", id, state)
		}
		if state == "filed" && f[7] == "-" {
			return fmt.Errorf("%s: missing filing date", id)
		}
		if f[7] != "-" && (f[6] == "-" || f[7] < f[6] || f[8] == "-") {
			return fmt.Errorf("%s: check approval date and policy/licence record", id)
		}
		if f[4] == "-" {
			warn("needs a target date")
		}
		if strings.HasPrefix(wp, current+".") && f[7] == "-" && state != "carried" {
			warn("unfiled for current milestone")
		}
		if f[5] != "-" && f[6] == "-" && today > dates[5].AddDate(0, 0, 7).Format(time.DateOnly) {
			warn("draft awaiting owner for over a week")
		}
		if state != "carried" && (f[4] != "-" && today >= dates[4].AddDate(0, 0, -14).Format(time.DateOnly) || f[6] != "-" && today >= dates[6].AddDate(0, 0, 14).Format(time.DateOnly)) {
			warn("review local patch or fallback")
		}
	}
	if current == "" || len(seen) == 0 {
		return fmt.Errorf("missing milestone or upstream rows")
	}
	return nil
}
