package search

import (
	"slices"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	entries := []Entry{
		{Label: "Marigold"}, {Label: "Old Gold"}, {Label: "Gold", Words: []string{"rich", "Metal"}}, {Label: "Crème brûlée"}, {Label: "ProgressBar"},
		{Label: "Chrome", Words: []string{"gold plated", "heavy metal"}}, {Label: "Straße"}, {Label: "Café"}, {Label: "Crowbar"},
	}
	for query, want := range map[string]string{
		"gold":      "Gold, Old Gold, Chrome, Marigold",
		"GOLD":      "Gold, Old Gold, Chrome, Marigold",
		"  ":        "Marigold, Old Gold, Gold, Crème brûlée, ProgressBar, Chrome, Straße, Café, Crowbar",
		"brulee":    "Crème brûlée",
		"crème":     "Crème brûlée",
		"cafe":      "Café",
		"strasse":   "Straße",
		"bar":       "ProgressBar, Crowbar",
		"metal":     "Gold, Chrome",
		"gold rich": "Gold",
		"etal":      "Gold, Chrome",
		"gold x":    "",
	} {
		var got []string
		for _, i := range Find(query, entries) {
			got = append(got, entries[i].Label)
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%q: got %s, want %s", query, s, want)
		}
	}
	if got := Find("a", nil); !slices.Equal(got, nil) {
		t.Errorf("got %v", got)
	}
}
