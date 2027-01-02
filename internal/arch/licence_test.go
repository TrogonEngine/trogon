package arch_test

// Licence check (docs/blueprint/01-vision-scope-constraints.md, "Dependency
// Policy", item 5: record each licence). Every module the engine module's
// packages depend on, on any of the seven cross-build targets, has its
// licence files read from the module cache and classified by their text.
// The result must match the record in tools/lint/licences.txt line for
// line, and every licence must be on allowedLicences. A new module, a
// module that is gone, and a licence that changed all fail until the
// record is updated in a reviewed change:
//
//	go test ./internal/arch -run TestLicences -write-licences   # rewrites the record

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var writeLicences = flag.Bool("write-licences", false, "rewrite tools/lint/licences.txt from the module cache")

const licenceRecord = "tools/lint/licences.txt"

// allowedLicences are the licences a dependency may carry: permissive ones
// that allow static linking into a closed binary with attribution. Any
// other (GPL, LGPL, AGPL, MPL, unknown) needs a decision record first.
var allowedLicences = []string{"Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT", "Zlib"}

// licenceFileRE matches the names of licence files at a module's root.
var licenceFileRE = regexp.MustCompile(`(?i)^(licen[cs]e|copying)([-._].*)?$`)

// A single LICENSE can give different terms for specific paths. In
// klauspost/compress a dashed rule followed by Files: starts each notice.
// Consecutive Files: lines can share a notice and must stay together.
var licenceSectionRE = regexp.MustCompile(`(?m)^-{5,}[ \t]*\r?\n(?:[ \t]*\r?\n)*Files:[ \t]+`)

func TestLicences(t *testing.T) {
	mods := buildModules(t)
	if len(mods) == 0 {
		t.Fatal("found no dependency modules")
	}
	dirs := moduleDirs(t, mods)

	// Keep auditing the original MIT notices by their source module names
	// after moving the code into the SDK. A second copy in the dependency
	// graph would mean a consumer still imports a standalone fork.
	for origin, dir := range map[string]string{
		orgPath + "audio":    "audio/drivers",
		orgPath + "ui":       "presentation/ui",
		orgPath + "ui/style": "presentation/ui/style",
	} {
		if _, ok := dirs[origin]; ok {
			t.Fatalf("%s is already bundled in %s", origin, dir)
		}
		dirs[origin] = dir
		mods = append(mods, origin)
	}

	got := map[string]string{} // module -> licences
	for _, mod := range mods {
		dir := dirs[mod]
		if dir == "" {
			t.Skipf("module cache unavailable: no directory for %s (run go mod download)", mod)
		}
		lic, err := moduleLicences(dir)
		if err != nil {
			t.Errorf("%s: %v", mod, err)
			continue
		}
		got[mod] = lic
	}

	if *writeLicences {
		if err := os.WriteFile(licenceRecord, []byte(formatLicences(got)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", licenceRecord)
	}
	data, err := os.ReadFile(licenceRecord)
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := parseLicences(string(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range checkLicences(got, recorded) {
		t.Error(v)
	}
}

// TestLicenceRulesCatchViolations proves the classifier and the record
// comparison fire.
func TestLicenceRulesCatchViolations(t *testing.T) {
	texts := map[string]string{
		"MIT License\n\nPermission is hereby granted, free of charge, to any person": "MIT",
		"Apache License\n Version 2.0, January 2004":                                 "Apache-2.0",
		"Redistribution and use in source and binary forms, with or without\nmodification, are permitted provided that the following conditions are met:\n" +
			"Neither the name of Google Inc. nor the names of its\ncontributors may be used": "BSD-3-Clause",
		"Redistribution and use in source and binary forms, with or without modification, are permitted":        "BSD-2-Clause",
		"Permission to use, copy, modify, and/or distribute this software for any\npurpose with or without fee": "ISC",
		"This software is provided 'as-is', without any express or implied warranty.\n" +
			"2. Altered source versions must be plainly marked as such": "Zlib",
		"GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007":            "GPL",
		"GNU LESSER GENERAL PUBLIC LICENSE\nVersion 2.1, February 1999":  "LGPL",
		"GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3, 19 November 2007": "AGPL",
		"Mozilla Public License Version 2.0":                             "MPL-2.0",
		"All rights reserved. Ask us.":                                   "unknown",
	}
	for text, want := range texts {
		if got := classifyLicence(text); got != want {
			t.Errorf("classifyLicence(%.40q) = %s, want %s", text, got, want)
		}
	}

	recorded := map[string]string{"example.com/a": "MIT", "example.com/b": "BSD-3-Clause", "example.com/gone": "MIT"}
	got := map[string]string{
		"example.com/a":   "MIT",
		"example.com/b":   "Apache-2.0",
		"example.com/new": "ISC",
		"example.com/gpl": "GPL",
	}
	recorded["example.com/gpl"] = "GPL"
	v := strings.Join(checkLicences(got, recorded), "\n")
	for _, want := range []string{
		"example.com/b: licence changed from BSD-3-Clause to Apache-2.0",
		"example.com/new: new module (ISC)",
		"example.com/gone: recorded but no longer in the build graph",
		"example.com/gpl: licence GPL is not allowed",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("violations %q do not mention %q", v, want)
		}
	}
	if strings.Contains(v, "example.com/a") {
		t.Errorf("an unchanged module was reported: %q", v)
	}

	// A module with two licence files (dual licensing) records both.
	dir := t.TempDir()
	for name, text := range map[string]string{
		"LICENSE-MIT":    "Permission is hereby granted, free of charge, to any person",
		"LICENSE-APACHE": "Apache License\nVersion 2.0",
		"NOTICE":         "not a licence",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if lic, err := moduleLicences(dir); err != nil || lic != "Apache-2.0,MIT" {
		t.Errorf("moduleLicences = %q, %v; want Apache-2.0,MIT", lic, err)
	}
	if _, err := moduleLicences(t.TempDir()); err == nil {
		t.Error("a module without a licence file passed")
	}
}

func TestLicenceSections(t *testing.T) {
	const base = "Redistribution and use in source and binary forms. Neither the name of the authors nor the names of its contributors."
	const notices = base + "\n-----\n\nFiles: http/*\nApache License\nVersion 2.0\n" +
		"-----\r\nFiles: a/*\r\nFiles: b/*\r\nPermission is hereby granted, free of charge, to any person\n" +
		"-----\nFiles: extra/*\n" + base
	for _, tc := range []struct{ extra, want string }{
		{"", "Apache-2.0,BSD-3-Clause,MIT"},
		{"All rights reserved.", "Apache-2.0,BSD-3-Clause,MIT,unknown"},
		{"GNU GENERAL PUBLIC LICENSE", "Apache-2.0,BSD-3-Clause,GPL,MIT"},
	} {
		dir := t.TempDir()
		text := notices
		if tc.extra != "" {
			text += "\n-----\nFiles: other/*\n" + tc.extra
		}
		if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := moduleLicences(dir)
		if err != nil || got != tc.want {
			t.Fatalf("moduleLicences = %q, %v, want %q", got, err, tc.want)
		}
		record := map[string]string{"example.org/mixed": got}
		if violations := checkLicences(record, record); (len(violations) != 0) != (tc.extra != "") {
			t.Fatalf("unexpected licence verdict for %q: %v", got, violations)
		}
	}
}

// checkLicences compares the licences found with the record.
func checkLicences(got, recorded map[string]string) []string {
	var out []string
	for _, mod := range slices.Sorted(maps.Keys(got)) {
		lic := got[mod]
		for id := range strings.SplitSeq(lic, ",") {
			if !slices.Contains(allowedLicences, id) {
				out = append(out, fmt.Sprintf("%s: licence %s is not allowed (allowed: %s); it needs a decision record",
					mod, id, strings.Join(allowedLicences, ", ")))
			}
		}
		switch old, ok := recorded[mod]; {
		case !ok:
			out = append(out, fmt.Sprintf("%s: new module (%s); add it to %s after checking its licence", mod, lic, licenceRecord))
		case old != lic:
			out = append(out, fmt.Sprintf("%s: licence changed from %s to %s; review it and update %s", mod, old, lic, licenceRecord))
		}
	}
	for _, mod := range slices.Sorted(maps.Keys(recorded)) {
		if _, ok := got[mod]; !ok {
			out = append(out, fmt.Sprintf("%s: recorded but no longer in the build graph; remove it from %s", mod, licenceRecord))
		}
	}
	return out
}

// moduleLicences classifies every licence file at a module's root and
// returns the sorted, comma-separated licence IDs.
func moduleLicences(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() || !licenceFileRE.MatchString(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return "", err
		}
		for _, section := range licenceSectionRE.Split(string(data), -1) {
			ids = append(ids, classifyLicence(section))
		}
	}
	if len(ids) == 0 {
		return "", errors.New("no licence file at the module root")
	}
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ","), nil
}

// classifyLicence names the licence a text holds, by phrases each licence
// carries. Copyleft licences are tested first, so a text that names one
// is never taken for a permissive licence it quotes.
func classifyLicence(text string) string {
	t := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	has := func(s ...string) bool {
		for _, x := range s {
			if !strings.Contains(t, x) {
				return false
			}
		}
		return true
	}
	switch {
	case has("gnu affero general public license"):
		return "AGPL"
	case has("gnu lesser general public license"), has("gnu library general public license"):
		return "LGPL"
	case has("gnu general public license"):
		return "GPL"
	case has("mozilla public license"):
		return "MPL-2.0"
	case has("apache license", "version 2.0"):
		return "Apache-2.0"
	case has("permission to use, copy, modify, and/or distribute this software for any purpose with or without fee"),
		has("permission to use, copy, modify, and distribute this software for any purpose with or without fee"):
		return "ISC"
	case has("this software is provided 'as-is'", "altered source versions must be plainly marked"):
		return "Zlib"
	case has("permission is hereby granted, free of charge, to any person"):
		return "MIT"
	case has("redistribution and use in source and binary forms"):
		if has("neither the name") || has("names of its contributors") || has("name of the copyright holder") {
			return "BSD-3-Clause"
		}
		return "BSD-2-Clause"
	}
	return "unknown"
}

// buildModules returns every module other than the engine's that a package
// of the engine module depends on, on any cross-build target.
func buildModules(t *testing.T) []string {
	t.Helper()
	set := map[string]bool{}
	for _, target := range crossTargets {
		for _, p := range listDeps(t, target, false, nil, "./...") {
			if p.Module != nil && p.Module.Path != modulePath {
				set[p.Module.Path] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// moduleDirs returns each module's directory in the module cache; a module
// not in the cache has none.
func moduleDirs(t *testing.T, mods []string) map[string]string {
	t.Helper()
	out := goCommand(t, nil, append([]string{"list", "-m", "-json=Path,Dir"}, mods...)...)
	dirs := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var m struct{ Path, Dir string }
		if err := dec.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decoding go list -m output: %v", err)
		}
		dirs[m.Path] = m.Dir
	}
	return dirs
}

const licenceHeader = `# Licences of every module the engine module's packages depend on, on any
# of the seven cross-build targets, checked by TestLicences
# (licence_test.go). Blueprint: section 1, "Dependency Policy", item 5.
# One module per line: <module path> <licence IDs, comma-separated>. Several
# IDs cover all licence files and separate file notices. Rewrite it with
#
#   go test ./internal/arch -run TestLicences -write-licences
#
# and review the diff. Agents may not edit this file (blueprint section 10).

`

func formatLicences(m map[string]string) string {
	var b strings.Builder
	b.WriteString(licenceHeader)
	for _, mod := range slices.Sorted(maps.Keys(m)) {
		fmt.Fprintf(&b, "%s %s\n", mod, m[mod])
	}
	return b.String()
}

func parseLicences(text string) (map[string]string, error) {
	out := map[string]string{}
	n := 0
	for line := range strings.Lines(text) {
		n++
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 2 {
			return nil, fmt.Errorf("%s:%d: want <module path> <licence IDs>", licenceRecord, n)
		}
		out[f[0]] = f[1]
	}
	return out, nil
}
