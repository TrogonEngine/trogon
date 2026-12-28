package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSDKSwitch(t *testing.T) {
	p, s := t.TempDir(), t.TempDir()
	writeFiles(t, p, map[string]string{"go.mod": "module game\ngo 1.27.0\nrequire " + engineModule + " v0.1.0\n", "go.work": "go 1.27.0\nuse .\nuse ./other\n"})
	writeFiles(t, s, map[string]string{"go.mod": "module " + engineModule + "\ngo 1.27.0\n", ".git/config": "hidden", "main.go": "package trogon"})
	for _, item := range []struct {
		dir   string
		embed bool
		want  string
	}{{s, false, s}, {s, true, "./engine-sdk"}, {"", false, ""}} {
		if err := SelectSDK(p, item.dir, item.embed); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(p, "go.work"))
		v := string(b)
		if !strings.Contains(v, "./other") || !strings.Contains(v, item.want) || item.dir == "" && strings.Contains(v, "engine-sdk") {
			t.Fatal(v)
		}
	}
	if _, err := os.Stat(filepath.Join(p, "engine-sdk/.git/config")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := SelectSDK(p, s, true); err == nil {
		t.Fatal("overwrote local SDK")
	}
}
