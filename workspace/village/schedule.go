package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/trogonengine/worlds/life"
)

type timetable struct {
	ID     string `json:"id"`
	Shifts []struct {
		At       string `json:"at"`
		Activity string `json:"activity"`
		Place    string `json:"place"`
	} `json:"shifts"`
	Places []string `json:"roam_places"`
	Radius uint16   `json:"roam_radius"`
	Rest   uint16   `json:"rest_seconds"`
}

// The cast owns IDs, models and homes. A campaign file can replace the
// schedule of a named resident without changing any other campaign.
func readSchedule(path string) ([]life.Resident, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("schedule exceeds 64 KiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var rows []timetable
	if err = dec.Decode(&rows); err != nil {
		return nil, fmt.Errorf("schedule: %w", err)
	}
	if len(rows) == 0 || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected one nonempty schedule array")
	}
	people := slices.Clone(cast[:])
	seen := map[string]bool{}
	for _, row := range rows {
		i := slices.IndexFunc(people, func(r life.Resident) bool { return r.ID == row.ID })
		if i < 0 || seen[row.ID] {
			return nil, fmt.Errorf("unknown or duplicate resident %q", row.ID)
		}
		seen[row.ID] = true
		r := &people[i]
		r.RoamPlaces, r.RoamRadius, r.RestSeconds = row.Places, row.Radius, row.Rest
		if row.Shifts == nil {
			continue
		}
		r.Shifts = nil
		for _, entry := range row.Shifts {
			at, err := time.Parse("15:04", entry.At)
			second := at.Hour()*3600 + at.Minute()*60
			if err != nil || len(entry.At) != 5 || len(r.Shifts) > 0 && second <= r.Shifts[len(r.Shifts)-1].Second {
				return nil, fmt.Errorf("%s: invalid or out-of-order time %q, expected ascending HH:MM", row.ID, entry.At)
			}
			place := entry.Place
			if place == "home" {
				place = r.Home
			}
			switch entry.Activity {
			case "break":
			case "work", "post", "mill", "lunch", "rest":
				if place == "" {
					return nil, fmt.Errorf("%s at %s needs a destination", row.ID, entry.At)
				}
			default:
				return nil, fmt.Errorf("%s at %s: unknown activity %q", row.ID, entry.At, entry.Activity)
			}
			r.Shifts = append(r.Shifts, life.Shift{Second: second, Place: place, Activity: entry.Activity})
		}
	}
	return people, nil
}

func working(a life.Actor) bool {
	return !a.Travelling && a.Destination != "" && (a.Activity == "post" || a.Activity == "mill" || a.Activity == "work")
}

func activity(a life.Actor) string {
	if a.Travelling && a.Destination != "" {
		return "to " + a.Destination
	}
	return a.Activity
}
