package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestManifestIsWellFormedXML(t *testing.T) {
	m, err := manifest("god3.test")
	if err != nil {
		t.Fatal(err)
	}
	d := xml.NewDecoder(bytes.NewReader(m))
	for {
		_, err := d.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("manifest is not well-formed: %v", err)
		}
	}
	for _, s := range requiredSettings {
		if !bytes.Contains(m, []byte(s)) {
			t.Errorf("manifest lacks %q", s)
		}
	}
	if _, err := manifest(`bad"name`); err == nil {
		t.Error("an assembly name with a quote was accepted")
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		if _, err := generate(dir, "god3.test", "", []string{"amd64", "arm64", "386"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, arch := range []string{"amd64", "arm64", "386"} {
		x, _ := os.ReadFile(filepath.Join(a, "rsrc_windows_"+arch+".syso"))
		y, _ := os.ReadFile(filepath.Join(b, "rsrc_windows_"+arch+".syso"))
		if len(x) == 0 || !bytes.Equal(x, y) {
			t.Errorf("%s: two runs differ or are empty", arch)
		}
	}
}

// testIcon returns a minimal .ico file holding two made-up images.
func testIcon() []byte {
	le := binary.LittleEndian
	imgs := [][]byte{bytes.Repeat([]byte{1}, 40), bytes.Repeat([]byte{2}, 72)}
	b := make([]byte, 6+16*len(imgs))
	le.PutUint16(b[2:], 1)
	le.PutUint16(b[4:], uint16(len(imgs)))
	for i, img := range imgs {
		e := b[6+16*i:]
		e[0], e[1] = byte(16*(i+1)), byte(16*(i+1))
		le.PutUint16(e[4:], 1)
		le.PutUint16(e[6:], 32)
		le.PutUint32(e[8:], uint32(len(img)))
		le.PutUint32(e[12:], uint32(len(b)))
		b = append(b, img...)
	}
	return b
}

func goTool(t *testing.T) string {
	t.Helper()
	g := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		g += ".exe"
	}
	if _, err := os.Stat(g); err != nil {
		if g, err = exec.LookPath("go"); err != nil {
			t.Skip("no go command")
		}
	}
	return g
}

// TestLinkedBinaryCarriesTheResources links the probe program with the
// generated .syso files for each Windows architecture and reads the
// manifest and the icon back out of the executable. On Windows it also
// runs the probe and asks the system what it applied.
func TestLinkedBinaryCarriesTheResources(t *testing.T) {
	if testing.Short() {
		t.Skip("links programs")
	}
	src, err := os.ReadFile(filepath.Join("testdata", "probe", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	icon := testIcon()
	goCmd := goTool(t)
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			dir := t.TempDir()
			iconPath := filepath.Join(dir, "app.ico")
			files := map[string][]byte{
				"go.mod":  []byte("module probe\n\ngo 1.27\n"),
				"main.go": src,
				"app.ico": icon,
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := generate(dir, "god3.probe", iconPath, []string{arch}); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, "probe.exe")
			buildWindows(t, goCmd, dir, arch, exe)

			if err := check(exe); err != nil {
				t.Fatal(err)
			}
			f, err := pe.Open(exe)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			want, _ := manifest("god3.probe")
			if got, err := findResource(f, rtManifest, 1); err != nil || !bytes.Equal(got, want) {
				t.Errorf("manifest in the executable: %v\n%s", err, got)
			}
			if got, err := findResource(f, rtIcon, 2); err != nil || !bytes.Equal(got, bytes.Repeat([]byte{2}, 72)) {
				t.Errorf("icon 2 in the executable: %v %v", err, got)
			}
			group, err := findResource(f, rtGroupIcon, 1)
			if err != nil || len(group) != 6+14*2 || binary.LittleEndian.Uint16(group[6+14+12:]) != 2 {
				t.Errorf("icon group in the executable: %v %v", err, group)
			}

			if runtime.GOOS != "windows" || runtime.GOARCH != arch {
				return
			}
			out, err := exec.Command(exe).CombinedOutput()
			if err != nil {
				t.Fatalf("probe: %v\n%s", err, out)
			}
			t.Logf("probe: %s", out)
			for _, want := range []string{"per-monitor-v2=1", "acp=65001"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("probe output %q lacks %q", out, want)
				}
			}
		})
	}
}

// buildWindows links the module in dir for windows/arch into exe. The
// module is a throwaway in a temporary directory: no VCS stamp (a parent
// directory may be an unrelated or broken checkout) and no workspace.
func buildWindows(t *testing.T, goCmd, dir, arch, exe string) {
	t.Helper()
	cmd := exec.Command(goCmd, "build", "-buildvcs=false", "-o", exe, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
}

func TestCheckRejectsABinaryWithoutAManifest(t *testing.T) {
	if testing.Short() {
		t.Skip("links programs")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module bare\n\ngo 1.27\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	exe := filepath.Join(dir, "bare.exe")
	buildWindows(t, goTool(t), dir, "amd64", exe)
	if err := check(exe); err == nil || !strings.Contains(err.Error(), "no application manifest") {
		t.Errorf("check = %v, want a missing-manifest error", err)
	}
}
