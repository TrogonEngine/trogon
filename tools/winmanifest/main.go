// Command winmanifest writes the Windows application manifest, and
// optionally the icon, of an engine binary as .syso files that the Go
// linker embeds, with no cgo and no resource compiler (blueprint §15.11).
//
// The manifest makes the process:
//
//   - DPI aware per monitor (v2, falling back to v1), so windows are sharp
//     and get the suggested rectangle when they move between monitors;
//   - long-path aware, so paths over 260 characters work where the system
//     allows them;
//   - use UTF-8 as its ANSI code page, for any FFI call that takes narrow
//     strings;
//   - load version 6 of the common controls, for native dialogs;
//   - run as the invoking user and declare Windows 10 and 11 support.
//
// Usage, from a main package's directory (normally through go:generate):
//
//	go run github.com/trogonengine/trogon/tools/winmanifest -name god3.game [-icon app.ico]
//
// It writes rsrc_windows_<arch>.syso for amd64 and arm64 (see -arch). A
// windowed program is also linked with -ldflags=-H=windowsgui; that is a
// build flag, not part of the manifest.
//
// With -check, it reads a linked Windows executable instead and fails
// unless it carries a manifest with these settings.
package main

import (
	"bytes"
	"debug/pe"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// manifestTemplate is the application manifest. %s is the assembly name.
const manifestTemplate = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="%s" version="1.0.0.0" processorArchitecture="*"/>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <!-- Windows 10 and 11 -->
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    </windowsSettings>
  </application>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
</assembly>
`

// requiredSettings are the manifest fragments -check looks for.
var requiredSettings = []string{
	"PerMonitorV2",
	"<longPathAware xmlns=\"http://schemas.microsoft.com/SMI/2016/WindowsSettings\">true</longPathAware>",
	"<activeCodePage xmlns=\"http://schemas.microsoft.com/SMI/2019/WindowsSettings\">UTF-8</activeCodePage>",
	"Microsoft.Windows.Common-Controls",
}

// assemblyName is what an assembly name may contain.
var assemblyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// manifest returns the manifest for an assembly name.
func manifest(name string) ([]byte, error) {
	if !assemblyName.MatchString(name) {
		return nil, fmt.Errorf("invalid assembly name %q: use letters, digits, '.', '_' and '-'", name)
	}
	return []byte(fmt.Sprintf(manifestTemplate, name)), nil
}

// generate writes one .syso per architecture into dir and returns the
// paths.
func generate(dir, name, icon string, arches []string) ([]string, error) {
	m, err := manifest(name)
	if err != nil {
		return nil, err
	}
	res := []resource{{typ: rtManifest, id: 1, data: m}} // ID 1: the process manifest
	if icon != "" {
		ico, err := os.ReadFile(icon)
		if err != nil {
			return nil, err
		}
		icons, err := iconResources(ico)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", icon, err)
		}
		res = append(res, icons...)
	}
	var paths []string
	for _, arch := range arches {
		machine, ok := machines[arch]
		if !ok {
			return nil, fmt.Errorf("unsupported architecture %q", arch)
		}
		obj, err := coffObject(machine, res)
		if err != nil {
			return nil, err
		}
		path := filepath.Join(dir, "rsrc_windows_"+arch+".syso")
		if err := os.WriteFile(path, obj, 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// check verifies that the executable at path carries the manifest.
func check(path string) error {
	f, err := pe.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	m, err := findResource(f, rtManifest, 1)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if m == nil {
		return fmt.Errorf("%s: no application manifest (RT_MANIFEST 1)", path)
	}
	var missing []string
	for _, s := range requiredSettings {
		if !bytes.Contains(m, []byte(s)) {
			missing = append(missing, s)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: the manifest lacks %s", path, strings.Join(missing, ", "))
	}
	return nil
}

func run(args []string) error {
	fs := flag.NewFlagSet("winmanifest", flag.ContinueOnError)
	name := fs.String("name", "", "assembly name of the program, such as god3.game (required)")
	icon := fs.String("icon", "", "optional .ico file to embed as the program's icon")
	arch := fs.String("arch", "amd64,arm64", "comma-separated GOARCH values to write .syso files for")
	out := fs.String("o", ".", "directory to write the .syso files into")
	checkPath := fs.String("check", "", "check that this linked .exe carries the manifest, instead of generating")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *checkPath != "" {
		return check(*checkPath)
	}
	if *name == "" {
		return errors.New("-name is required")
	}
	_, err := generate(*out, *name, *icon, strings.Split(*arch, ","))
	return err
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "winmanifest:", err)
		os.Exit(1)
	}
}
