package diagnostics

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// DefaultKeepBundles is how many crash bundles [Config.Bundles] keeps
// (blueprint §15.19: the 10 newest crash bundles are kept).
const DefaultKeepBundles = 10

// Files of a crash bundle (blueprint §13 M6.2: crash output, log tail,
// flight trace, build info and replay header in one folder).
const (
	bundleMarker       = ".trogon-crash-bundle"
	BundleReport       = "report.txt"        // the crash, hang or error report
	BundleTrace        = "flight.trace"      // the flight-recorder window, when on
	BundleBuild        = "build.txt"         // version, build summary and module list
	BundleLogTail      = "log-tail.txt"      // the end of the release log
	BundleReplayHeader = "replay-header.txt" // what replays the session, from the game
	BundleFatalOutput  = "output.txt"        // the runtime's own crash output
)

// bundled reports whether the report named base goes into a bundle
// folder: with [Config.Bundles] on, every report but a hitch does.
func (p *Plugin) bundled(base string) bool {
	return p.cfg.Bundles && !strings.HasPrefix(base, "hitch-")
}

// reportFile returns where the report named base keeps the file that
// would otherwise be base+ext: inside its bundle folder when bundled.
func (p *Plugin) reportFile(base, ext, bundleName string) string {
	if p.bundled(base) {
		return filepath.Join(p.cfg.Dir, base, bundleName)
	}
	return filepath.Join(p.cfg.Dir, base+ext)
}

// writeBundle writes the rest of a bundle next to its report, redacts it
// and drops the oldest bundles past the cap. Errors writing the extras
// are noted in the report folder but do not fail the report.
func (p *Plugin) writeBundle(base string) {
	dir := filepath.Join(p.cfg.Dir, base)
	// A LogTail callback may use Bundles to attach the game's own trace.
	marked := writeFile(filepath.Join(dir, bundleMarker), nil) == nil
	_ = writeFile(filepath.Join(dir, BundleBuild), []byte(p.redact(p.buildInfo())))
	if p.cfg.LogTail != nil {
		_ = writeFile(filepath.Join(dir, BundleLogTail), []byte(p.redact(string(p.cfg.LogTail()))))
	}
	if p.cfg.ReplayHeader != nil {
		_ = writeFile(filepath.Join(dir, BundleReplayHeader), []byte(p.redact(string(p.cfg.ReplayHeader()))))
	}
	if marked {
		p.pruneBundles(base)
	}
}

// buildInfo is the bundle's build file: the version first, then the
// build summary and the module list.
func (p *Plugin) buildInfo() string {
	var b strings.Builder
	fmt.Fprintf(&b, "version %s\n%s\n", cmp.Or(p.cfg.Version, "unknown"), buildSummary())
	if bi, ok := debug.ReadBuildInfo(); ok {
		b.WriteString("\n" + bi.String())
	}
	return b.String()
}

// Bundles returns the crash bundle folders in the report directory,
// newest first.
func (p *Plugin) Bundles() []string {
	entries, err := os.ReadDir(p.cfg.Dir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && isBundleName(e.Name()) {
			dir := filepath.Join(p.cfg.Dir, e.Name())
			if dir == filepath.Dir(p.fatalPath) {
				continue
			}
			if info, err := os.Lstat(filepath.Join(dir, bundleMarker)); err == nil && info.Mode().IsRegular() {
				dirs = append(dirs, e.Name())
			}
		}
	}
	// Names carry the time as YYYYMMDD-HHMMSS.mmm after the kind.
	slices.SortFunc(dirs, func(a, b string) int { return cmp.Compare(bundleTime(b), bundleTime(a)) })
	for i, d := range dirs {
		dirs[i] = filepath.Join(p.cfg.Dir, d)
	}
	return dirs
}

func isBundleName(name string) bool {
	kind, _, ok := strings.Cut(name, "-")
	return ok && kind != "" && kind != "hitch" && bundleTime(name) != ""
}

// bundleTime returns the sortable time part of a report name such as
// "crash-20261209-101500.123-f42-p1234".
func bundleTime(name string) string {
	parts := strings.Split(name, "-")
	if len(parts) < 5 {
		return ""
	}
	date, clock := parts[len(parts)-4], parts[len(parts)-3]
	if len(date) != 8 || len(clock) != 10 {
		return ""
	}
	return date + clock
}

// pruneBundles removes the oldest bundles past [Config.KeepBundles],
// never keep, the one just written. An empty keep means that none was.
func (p *Plugin) pruneBundles(keep string) {
	all := p.Bundles()
	limit := cmp.Or(p.cfg.KeepBundles, DefaultKeepBundles)
	if limit < 1 {
		limit = 1
	}
	// Reserve space for the new bundle even on a clock rollback or a timestamp tie.
	remaining := limit
	if keep != "" {
		remaining--
	}
	for _, dir := range all {
		if filepath.Base(dir) == keep {
			continue
		}
		if remaining > 0 {
			remaining--
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// ConsentNeeded reports whether the game must ask before a crash bundle
// leaves the machine: only when an upload hook is registered (blueprint
// §15.19). Without one, bundles stay on disk and nothing is asked.
func (p *Plugin) ConsentNeeded() bool { return p.cfg.Upload != nil }

// Upload sends the bundle folder dir through [Config.Upload]. Call it
// only after the player agreed. Without a hook it does nothing. A bundle
// that cannot be redacted is not sent.
func (p *Plugin) Upload(dir string) error {
	if p.cfg.Upload == nil {
		return nil
	}
	if err := p.redactOutput(dir); err != nil {
		return err
	}
	return p.cfg.Upload(dir)
}

// redactOutput redacts what the runtime wrote into the bundle folder dir. The
// runtime writes while the process dies, so a later run has to do it. A bundle
// of a game that still runs holds nothing to redact yet and stays untouched.
func (p *Plugin) redactOutput(dir string) error {
	if !p.cfg.Redact {
		return nil
	}
	path := filepath.Join(dir, BundleFatalOutput)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		if text := p.redact(string(data)); text != string(data) {
			err = core.WriteFileAtomic(path, []byte(text))
		}
	}
	if err != nil {
		return fmt.Errorf("diag: redact a crash bundle: %w", err)
	}
	return nil
}

// tidyBundles redacts the bundles of earlier runs and drops the oldest past
// the cap: a run that died of a fatal error could do neither.
func (p *Plugin) tidyBundles() {
	if !p.cfg.Bundles {
		return
	}
	p.pruneBundles("")
	for _, dir := range p.Bundles() {
		if err := p.redactOutput(dir); err != nil {
			fmt.Fprintln(p.cfg.Stderr, err)
		}
	}
}

// redact removes personal data from bundle text when [Config.Redact] is
// on: the home directory becomes "~" and the user name "<user>"
// (blueprint §15.19).
func (p *Plugin) redact(s string) string {
	if !p.cfg.Redact {
		return s
	}
	home, _ := os.UserHomeDir()
	return RedactPersonal(s, home, userName(home))
}

func userName(home string) string {
	for _, k := range []string{"USER", "LOGNAME", "USERNAME"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	if home != "" {
		return filepath.Base(home)
	}
	return ""
}

// RedactPersonal replaces the home directory in s (as given and with
// symlinks resolved) with "~", and the user name, where it stands as a
// word of its own, with "<user>". A Windows directory is also found with
// slashes, as in a Go stack, and with doubled backslashes, as in a log.
// Names shorter than three characters are left alone: they would match too
// much.
func RedactPersonal(s, home, user string) string {
	homes := []string{home}
	if real, err := filepath.EvalSymlinks(home); err == nil && real != home {
		homes = append(homes, real)
	}
	for _, h := range homes {
		if strings.Contains(h, `\`) {
			homes = append(homes, strings.ReplaceAll(h, `\`, "/"), strings.ReplaceAll(h, `\`, `\\`))
		}
	}
	slices.SortFunc(homes, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, h := range homes {
		h = strings.TrimRight(h, `/\`)
		if len(h) > 1 {
			s = strings.ReplaceAll(s, h, "~")
		}
	}
	if len(user) < 3 {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, user)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(user)
		// A user who is called "user" stands in the mark itself.
		marked := i > 0 && s[i-1] == '<' && strings.HasPrefix(s[i:], "user>")
		if !marked && (i == 0 || !wordByte(s[i-1])) && (end == len(s) || !wordByte(s[end])) {
			b.WriteString(s[:i] + "<user>")
		} else {
			b.WriteString(s[:end])
		}
		s = s[end:]
	}
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c >= 0x80
}
