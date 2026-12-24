// Command macapp wraps a built macOS executable into an application bundle,
// Name.app, so it gets a Dock icon, a menu bar and Cmd+Q, and can later be
// signed and notarized (blueprint §15.11). It is pure Go and runs on any
// OS, so a Linux machine can package a cross-built binary.
//
// Usage:
//
//	go run github.com/trogonengine/trogon/tools/macapp -bin game -id com.example.game [-name Game] [-icon game.icns] [-o dist]
//
// The bundle holds:
//
//	Name.app/Contents/Info.plist      bundle ID, version, minimum macOS, high-DPI
//	Name.app/Contents/PkgInfo
//	Name.app/Contents/MacOS/<binary>
//	Name.app/Contents/Resources/<icon>.icns   (with -icon)
//
// Info.plist marks the app NSHighResolutionCapable, so Retina displays get
// full-resolution surfaces, and names NSApplication as its principal
// class. An existing bundle at the same path is replaced once the new one is
// complete. Signing is a separate step (codesign).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// bundleConfig is what goes into a bundle.
type bundleConfig struct {
	Binary     string // path of the executable to wrap
	Name       string // bundle name, shown in the Dock and menu bar
	ID         string // reverse-DNS bundle identifier
	Version    string // CFBundleShortVersionString
	Build      string // CFBundleVersion
	MinOS      string // LSMinimumSystemVersion
	Category   string // LSApplicationCategoryType
	Icon       string // optional .icns file
	OutDir     string // where Name.app is created
	Executable string // file name inside Contents/MacOS; the binary's own name by default
}

var (
	bundleIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	versionPattern  = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}$`)
)

func (c *bundleConfig) validate() error {
	switch {
	case c.Binary == "":
		return errors.New("-bin is required")
	case !bundleIDPattern.MatchString(c.ID):
		return fmt.Errorf("bundle ID %q is not reverse-DNS (letters, digits, '-', dot-separated)", c.ID)
	case !versionPattern.MatchString(c.Version):
		return fmt.Errorf("version %q is not 1 to 3 dot-separated numbers", c.Version)
	case !versionPattern.MatchString(c.Build):
		return fmt.Errorf("build %q is not 1 to 3 dot-separated numbers", c.Build)
	case !versionPattern.MatchString(c.MinOS):
		return fmt.Errorf("minimum macOS %q is not a version", c.MinOS)
	case c.Name == "" || strings.ContainsAny(c.Name, "/:"):
		return fmt.Errorf("bad bundle name %q", c.Name)
	case c.Executable == "" || strings.ContainsAny(c.Executable, "/\\"):
		return fmt.Errorf("bad executable name %q", c.Executable)
	}
	return nil
}

// infoPlist returns the bundle's Info.plist entries, in file order.
func infoPlist(c bundleConfig) []plistEntry {
	e := []plistEntry{
		{"CFBundleDevelopmentRegion", "en"},
		{"CFBundleDisplayName", c.Name},
		{"CFBundleExecutable", c.Executable},
		{"CFBundleIdentifier", c.ID},
		{"CFBundleInfoDictionaryVersion", "6.0"},
		{"CFBundleName", c.Name},
		{"CFBundlePackageType", "APPL"},
		{"CFBundleShortVersionString", c.Version},
		{"CFBundleSignature", "????"},
		{"CFBundleVersion", c.Build},
		{"LSApplicationCategoryType", c.Category},
		{"LSMinimumSystemVersion", c.MinOS},
		{"NSHighResolutionCapable", true},
		{"NSPrincipalClass", "NSApplication"},
		{"NSSupportsAutomaticGraphicsSwitching", true},
	}
	if c.Icon != "" {
		e = append(e, plistEntry{"CFBundleIconFile", filepath.Base(c.Icon)})
	}
	return e
}

// makeBundle builds the bundle and returns its path.
func makeBundle(c bundleConfig) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.OutDir, 0o755); err != nil {
		return "", err
	}
	// Build beside the bundle, so a failure leaves an existing one alone.
	tmp, err := os.MkdirTemp(c.OutDir, ".macapp-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	built := filepath.Join(tmp, c.Name+".app")
	contents := filepath.Join(built, "Contents")
	for _, d := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(contents, d), 0o755); err != nil {
			return "", err
		}
	}
	plist, err := encodePlist(infoPlist(c))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), plist, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(contents, "PkgInfo"), []byte("APPL????"), 0o644); err != nil {
		return "", err
	}
	if err := copyFile(c.Binary, filepath.Join(contents, "MacOS", c.Executable), 0o755); err != nil {
		return "", err
	}
	if c.Icon != "" {
		if err := copyFile(c.Icon, filepath.Join(contents, "Resources", filepath.Base(c.Icon)), 0o644); err != nil {
			return "", err
		}
	}
	app := filepath.Join(c.OutDir, c.Name+".app")
	if err := os.RemoveAll(app); err != nil {
		return "", err
	}
	return app, os.Rename(built, app)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func run(args []string) error {
	fs := flag.NewFlagSet("macapp", flag.ContinueOnError)
	var c bundleConfig
	fs.StringVar(&c.Binary, "bin", "", "the macOS executable to wrap (required)")
	fs.StringVar(&c.ID, "id", "", "bundle identifier, such as com.example.game (required)")
	fs.StringVar(&c.Name, "name", "", "bundle name; the binary's name by default")
	fs.StringVar(&c.Version, "version", "0.1.0", "user-visible version (CFBundleShortVersionString)")
	fs.StringVar(&c.Build, "build", "1", "build number (CFBundleVersion)")
	fs.StringVar(&c.MinOS, "min-macos", "11.0", "minimum macOS version (LSMinimumSystemVersion)")
	fs.StringVar(&c.Category, "category", "public.app-category.games", "LSApplicationCategoryType")
	fs.StringVar(&c.Icon, "icon", "", "optional .icns icon")
	fs.StringVar(&c.OutDir, "o", ".", "directory to create the bundle in")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c.Executable = filepath.Base(c.Binary)
	if c.Name == "" {
		c.Name = strings.TrimSuffix(c.Executable, filepath.Ext(c.Executable))
	}
	app, err := makeBundle(c)
	if err != nil {
		return err
	}
	fmt.Println(app)
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "macapp:", err)
		os.Exit(1)
	}
}
