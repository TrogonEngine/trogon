package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func loudnessFixtures(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for _, gain := range []float64{.125, .0625, .25, 0} {
		b := make([]byte, 44+48000*2)
		copy(b, "RIFF")
		copy(b[8:], "WAVEfmt ")
		copy(b[36:], "data")
		le := binary.LittleEndian
		for i, v := range map[int]uint32{4: uint32(len(b) - 8), 16: 16, 20: 0x10001, 24: 48000, 28: 96000, 32: 0x100002, 40: 96000} {
			le.PutUint32(b[i:], v)
		}
		for i := range 48000 {
			le.PutUint16(b[44+2*i:], uint16(int16(32767*gain*math.Sin(2*math.Pi*997*float64(i)/48000))))
		}
		name := filepath.Join(dir, string(rune('a'+len(paths)))+".wav")
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, name)
	}
	return paths
}

func TestLoudnessReport(t *testing.T) {
	paths := loudnessFixtures(t)
	var out bytes.Buffer
	args := []string{"-bus", "music", "-target-lufs", "-21"}
	if err := run(append(args, paths[0]), &out); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(append(args, paths...), &out); err == nil {
		t.Fatal("accepted out-of-range files")
	}
	dec := json.NewDecoder(&out)
	for i, path := range paths {
		var row struct {
			Path, Bus, Error string
			Level            float64 `json:"integrated_lufs"`
		}
		if err := dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		if row.Path != path || row.Bus != "music" || (row.Error == "") != (i == 0) {
			t.Fatal(i, row)
		}
		if i == 0 && math.Abs(row.Level+21.07) > .04 {
			t.Fatal(row)
		}
	}
}

func TestAudioProfile(t *testing.T) {
	paths := loudnessFixtures(t)
	t.Chdir(filepath.Dir(paths[0]))
	writeProfile(t, "profile.json", `{"target":"desktop","audio":{"music":{"target_lufs":-21,"tolerance_lu":1}}}`)
	args := []string{"-bus", "music", "-profile", "profile.json", "a.wav", "b.wav", "c.wav", "d.wav"}
	var first string
	for i := range 2 {
		var out bytes.Buffer
		if err := run(args, &out); err == nil {
			t.Fatal("violations passed")
		}
		if i == 1 && out.String() != first {
			t.Fatal("nondeterministic report")
		}
		first = out.String()
		dec := json.NewDecoder(&out)
		for _, want := range []string{"within", "below", "above", "invalid"} {
			var row struct {
				Status, Error, Action, Bus, Path string
				Target                           float64 `json:"target_lufs"`
				Tolerance                        float64 `json:"tolerance_lu"`
				Level                            float64 `json:"integrated_lufs"`
				Delta                            float64 `json:"delta_lu"`
			}
			if err := dec.Decode(&row); err != nil {
				t.Fatal(err)
			}
			if row.Status != want || row.Target != -21 || row.Tolerance != 1 || row.Bus != "music" || row.Path == "" {
				t.Fatal(row)
			}
			if want != "invalid" && row.Level-row.Target != row.Delta {
				t.Fatal(row)
			}
			if want != "within" && (row.Error == "" || row.Action == "") {
				t.Fatal(row)
			}
		}
	}
	t.Log(first)
	for _, extra := range [][]string{{"-target-lufs", "-21"}, {"-tolerance-lu", "2"}} {
		if err := run(append(append([]string{}, args[:4]...), append(extra, "a.wav")...), &bytes.Buffer{}); err == nil {
			t.Fatal("ambiguous policy")
		}
	}
	if err := run([]string{"-bus", "music", "-target-lufs", "-21", "-tolerance-lu", "0.01", "a.wav"}, &bytes.Buffer{}); err == nil {
		t.Fatal("ignored tight tolerance")
	}
}
