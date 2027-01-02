package core

import (
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// UserPaths holds absolute directories, except Lock which is a file.
// Logs and crash bundles share State.
type UserPaths struct {
	Saves, Settings, State, Cache, Lock string
}

// ResolvePaths computes the platform table without touching the filesystem.
// The environment is injected so launchers can inspect another profile.
func ResolvePaths(goos, app, home string, getenv func(string) string) (UserPaths, error) {
	if app == "" || app == "." || app == ".." || strings.ContainsAny(app, "/\\:\x00") {
		return UserPaths{}, fmt.Errorf("invalid application ID %q", app)
	}
	if goos == "windows" {
		local := getenv("LOCALAPPDATA")
		absolute := func(dir string) bool {
			return len(dir) >= 3 && dir[1] == ':' && (dir[2] == '\\' || dir[2] == '/') || strings.HasPrefix(dir, `\\`)
		}
		if !absolute(home) {
			return UserPaths{}, fmt.Errorf("invalid user profile")
		}
		if !absolute(local) {
			local = home + `\AppData\Local`
		}
		join := func(dir, suffix string) string {
			return strings.TrimRight(strings.ReplaceAll(dir, "/", `\`), `\`) + `\` + suffix
		}
		root := join(local, app)
		return UserPaths{Saves: join(home, `Saved Games\`+app), Settings: join(root, "Settings"), State: join(root, "Logs"), Cache: join(root, "Cache"), Lock: join(root, app+".lock")}, nil
	}
	if !path.IsAbs(home) {
		return UserPaths{}, fmt.Errorf("user home must be absolute")
	}
	switch goos {
	case "darwin":
		root := path.Join(home, "Library", "Application Support", app)
		return UserPaths{Saves: path.Join(root, "Saves"), Settings: path.Join(root, "Settings"), State: path.Join(home, "Library/Logs", app), Cache: path.Join(home, "Library/Caches", app), Lock: path.Join(root, app+".lock")}, nil
	case "linux":
		dir := func(key, fallback string) string {
			if value := getenv(key); path.IsAbs(value) {
				return path.Join(value, app)
			}
			return path.Join(home, fallback, app)
		}
		state := dir("XDG_STATE_HOME", ".local/state")
		lock := getenv("XDG_RUNTIME_DIR")
		if !path.IsAbs(lock) {
			lock = state
		}
		return UserPaths{Saves: path.Join(dir("XDG_DATA_HOME", ".local/share"), "saves"), Settings: dir("XDG_CONFIG_HOME", ".config"), State: state, Cache: dir("XDG_CACHE_HOME", ".cache"), Lock: path.Join(lock, app+".lock")}, nil
	default:
		return UserPaths{}, fmt.Errorf("no desktop paths for %s", goos)
	}
}

// PreparePaths checks each directory by creating and removing a private
// file. An unusable override falls back to its platform default.
func PreparePaths(app string, log *slog.Logger) (UserPaths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return UserPaths{}, err
	}
	dirs, err := ResolvePaths(runtime.GOOS, app, home, os.Getenv)
	if err != nil {
		return UserPaths{}, err
	}
	defaults, err := ResolvePaths(runtime.GOOS, app, home, func(string) string { return "" })
	if err != nil {
		return UserPaths{}, err
	}
	if log == nil {
		log = slog.Default()
	}
	check := func(dir string) error {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".write-test-*")
		if err != nil {
			return err
		}
		closeErr := f.Close()
		if err := os.Remove(f.Name()); err != nil {
			return err
		}
		return closeErr
	}
	for _, p := range []struct {
		dir      *string
		fallback string
	}{
		{&dirs.State, defaults.State}, {&dirs.Settings, defaults.Settings}, {&dirs.Saves, defaults.Saves}, {&dirs.Cache, defaults.Cache},
	} {
		if err := check(*p.dir); err != nil {
			if *p.dir == p.fallback {
				return UserPaths{}, err
			}
			log.Warn("unusable user directory", "error", err, "fallback", p.fallback)
			if err := check(p.fallback); err != nil {
				return UserPaths{}, err
			}
			*p.dir = p.fallback
		}
	}
	if err := check(filepath.Dir(dirs.Lock)); err != nil {
		if runtime.GOOS != "linux" {
			return UserPaths{}, err
		}
		dirs.Lock = filepath.Join(dirs.State, app+".lock")
		log.Warn("using state directory for lock", "error", err)
	}
	return dirs, nil
}

// PicturesDir returns the user's pictures folder, which may not exist yet.
func PicturesDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return resolvePictures(runtime.GOOS, home, os.Getenv, os.ReadFile)
}

func resolvePictures(goos, home string, getenv func(string) string, read func(string) ([]byte, error)) (string, error) {
	switch goos {
	case "windows", "darwin":
		return filepath.Join(home, "Pictures"), nil
	case "linux":
	default:
		return "", fmt.Errorf("no pictures folder on %s", goos)
	}
	config := getenv("XDG_CONFIG_HOME")
	if !path.IsAbs(config) {
		config = path.Join(home, ".config")
	}
	// The desktop translates the folder's name and keeps it in this file.
	data, _ := read(path.Join(config, "user-dirs.dirs"))
	for line := range strings.Lines(string(data)) {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_PICTURES_DIR=")
		if !ok {
			continue
		}
		v = strings.ReplaceAll(strings.Trim(v, `"`), `\`, "")
		if rest, ok := strings.CutPrefix(v, "$HOME"); ok {
			v = path.Join(home, rest)
		}
		// The home folder itself means that there is none.
		if v = path.Clean(v); path.IsAbs(v) && v != path.Clean(home) {
			return v, nil
		}
	}
	return path.Join(home, "Pictures"), nil
}
