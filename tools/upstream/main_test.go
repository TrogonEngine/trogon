package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestLedger(t *testing.T) {
	const row = "Current milestone: M3\n| U1 | M3.10 | draft | 2027-01-15 | 2026-12-24 | - | - | - |"
	for _, tc := range []struct {
		date     string
		warnings int
	}{{"2026-12-31", 1}, {"2027-01-01", 3}} {
		var b strings.Builder
		if err := check(row, tc.date, &b); err != nil || strings.Count(b.String(), "warning:") != tc.warnings {
			t.Fatalf("%s: %v %s", tc.date, err, b.String())
		}
	}
	for _, bad := range []string{row + "\n" + row, strings.Replace(row, "draft", "filed", 1), strings.Replace(row, "01-15", "02-30", 1)} {
		if check(bad, "2026-12-31", &strings.Builder{}) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestRoadmapCoverage(t *testing.T) {
	roadmap, err := os.ReadFile("../../docs/blueprint/13-roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := os.ReadFile("../../docs/upstream/README.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`(?m)^\| (U[0-9]+[a-z]?(?:, U[0-9]+[a-z]?)*) \|`).FindAllStringSubmatch(string(roadmap), -1)
	if len(rows) == 0 {
		t.Fatal("no upstream items found in roadmap")
	}
	for _, row := range rows {
		for _, id := range strings.Split(row[1], ", ") {
			if !strings.Contains(string(calendar), "\n| "+id+" |") {
				t.Errorf("missing calendar entry for %s", id)
			}
		}
	}
}

func TestReviewDeadlineWithoutSchedule(t *testing.T) {
	const row = "Current milestone: M3\n| U1 | M3.10 | filed | - | 2026-12-10 | 2026-12-11 | 2026-12-12 | policy and licence link |"
	var b strings.Builder
	if err := check(row, "2026-12-25", &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "needs a target date") || !strings.Contains(b.String(), "review local patch") {
		t.Fatal(b.String())
	}
}
