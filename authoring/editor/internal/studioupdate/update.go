// Package studioupdate prepares a newer standalone Trogon Studio for the next launch.
// The SDK, project files and the original executable are never rewritten.
package studioupdate

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	module   = "github.com/trogonengine/trogon"
	command  = module + "/authoring/editor/cmd/studio"
	releases = "https://api.github.com/repos/TrogonEngine/trogon/releases?per_page=100"
)

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[1-9][0-9]*)?$`)

// Accept only Studio's release tags. Never opt a stable installation into previews.
func eligible(current, tag string) bool {
	return semver.IsValid(current) && releaseTag.MatchString(tag) && semver.IsValid(tag) &&
		semver.Major(current) == semver.Major(tag) && semver.Compare(tag, current) > 0 &&
		(semver.Prerelease(current) != "" || semver.Prerelease(tag) == "")
}

// Latest returns the newest eligible published release, or current if up to date.
func Latest(ctx context.Context, current string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Trogon-Studio/"+current)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Studio releases: %s", resp.Status)
	}
	return selectVersion(current, io.LimitReader(resp.Body, 4<<20))
}

func selectVersion(current string, r io.Reader) (string, error) {
	var list []struct {
		Tag     string `json:"tag_name"`
		Draft   bool   `json:"draft"`
		Preview bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return "", err
	}
	best := current
	for _, item := range list {
		if !item.Draft && (!item.Preview || semver.Prerelease(current) != "") &&
			eligible(current, item.Tag) && semver.Compare(item.Tag, best) > 0 {
			best = item.Tag
		}
	}
	return best, nil
}

func Cache() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("Studio needs an absolute user cache path")
	}
	return filepath.Join(dir, "Trogon", "Studio", runtime.GOOS+"-"+runtime.GOARCH), nil
}

func suffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// Build outside any project or workspace. Only a checked tag is taken from
// GitHub. Go resolves this fixed package through its proxy and checksum database.
func install(ctx context.Context, dir, tag string) error {
	cmd := goCommand(ctx, dir, "install", "-p=2", command+"@"+tag)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func goCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOBIN="+dir, "CGO_ENABLED=0", "GOOS="+runtime.GOOS,
		"GOARCH="+runtime.GOARCH, "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local",
		"GOPROXY=https://proxy.golang.org", "GOSUMDB=sum.golang.org", "GONOSUMDB=",
		"GOPRIVATE=", "GONOPROXY=", "GOINSECURE=")
	return cmd
}

func fingerprint(path, tag string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := buildinfo.Read(f)
	if err != nil {
		return "", err
	}
	if info.Path != command || info.Main.Path != module || info.Main.Version != tag ||
		info.Main.Replace != nil || info.Main.Sum == "" {
		return "", errors.New("unexpected Studio build identity")
	}
	var nativeOS, nativeArch bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "GOOS":
			nativeOS = setting.Value == runtime.GOOS
		case "GOARCH":
			nativeArch = setting.Value == runtime.GOARCH
		}
	}
	if !nativeOS || !nativeArch {
		return "", errors.New("Studio update is for a different platform")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Stage publishes a complete native executable in one rename on the same
// volume. An interrupted install never becomes a launch candidate.
func Stage(ctx context.Context, cache, current, tag string) error {
	if !eligible(current, tag) {
		return errors.New("ineligible Studio update")
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(cache, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := install(ctx, dir, tag); err != nil {
		return err
	}
	return publish(cache, filepath.Join(dir, "studio"+suffix()), tag)
}

func publish(cache, path, tag string) error {
	hash, err := fingerprint(path, tag)
	if err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(cache, tag+"_"+hash+suffix()))
}

// Ready returns the newest intact local upgrade. It works offline and the
// strict version increase prevents a launched copy from starting itself.
func Ready(cache, current string) (string, error) {
	files, err := os.ReadDir(cache)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	type candidate struct{ path, tag, hash string }
	var all []candidate
	for _, file := range files {
		base, ok := strings.CutSuffix(file.Name(), suffix())
		tag, hash, _ := strings.Cut(base, "_")
		if ok && file.Type().IsRegular() && len(hash) == 64 && eligible(current, tag) {
			all = append(all, candidate{filepath.Join(cache, file.Name()), tag, hash})
		}
	}
	sort.Slice(all, func(i, j int) bool { return semver.Compare(all[i].tag, all[j].tag) > 0 })
	for _, c := range all {
		if hash, err := fingerprint(c.path, c.tag); err == nil && hash == c.hash {
			return c.path, nil
		}
	}
	return "", nil
}
