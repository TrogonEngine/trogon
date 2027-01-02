package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// ReportTarget is empty (disabled), a GitHub owner/repository, or a public
// HTTPS endpoint. Do not put credentials in the game.
type ReportTarget string

func (t ReportTarget) isRepository() bool {
	return regexp.MustCompile("^[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$").MatchString(string(t))
}

func (t ReportTarget) Validate() error {
	if t == "" || t.isRepository() {
		return nil
	}
	u, err := url.Parse(string(t))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.ContainsAny(string(t), " \n\r\t") {
		return errors.New("use owner/repository or a public HTTPS URL without credentials, queries or fragments")
	}
	return nil
}

// PublicSummary deliberately excludes the original panic, log, paths, process
// arguments, environment, saves and replay. The bytes previewed are sent as-is.
func PublicSummary(report []byte) []byte {
	frameLine := regexp.MustCompile(`(?m)^\s+[^\r\n]*[/\\]([a-zA-Z0-9_.-]{1,64}\.go:[0-9]{1,8})(?:\s|$)`)
	frames := []string{}
	for _, m := range frameLine.FindAllSubmatch(report, 10) {
		frames = append(frames, string(m[1]))
	}
	data, _ := json.MarshalIndent(struct {
		Platform string
		Frames   []string
	}{runtime.GOOS + "/" + runtime.GOARCH, frames}, "", "  ")
	return data
}

type Review func(destination, summary string) bool

// OfferLatest writes a local preview, asks once and only shares an approved
// summary. A failed transfer stays pending for a future launch.
func (p *Plugin) OfferLatest(ctx context.Context, target ReportTarget, review Review) error {
	return p.offer(ctx, target, review, shareReport)
}

func (p *Plugin) offer(ctx context.Context, t ReportTarget, review Review, send func(context.Context, ReportTarget, []byte) error) error {
	if t == "" || review == nil {
		return nil
	}
	if err := t.Validate(); err != nil {
		return err
	}
	for _, dir := range p.Bundles() {
		if !strings.HasPrefix(filepath.Base(dir), "crash-") {
			continue
		}
		marked := filepath.Join(dir, "reviewed")
		if _, err := os.Lstat(marked); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		f, err := os.Open(filepath.Join(dir, BundleReport))
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(f, 65536))
		f.Close()
		if err != nil {
			return err
		}
		summary := PublicSummary(b)
		if err = core.WriteFileAtomic(filepath.Join(dir, "summary.json"), summary); err != nil {
			return err
		}
		if review(string(t), string(summary)) {
			if err = send(ctx, t, summary); err != nil {
				return err
			}
		}
		return core.WriteFileAtomic(marked, []byte("reviewed\n"))
	}
	return nil
}

func shareReport(ctx context.Context, t ReportTarget, b []byte) error {
	if t.isRepository() {
		link := "https://github.com/" + string(t) + "/issues/new?title=Game+crash&body=" + url.QueryEscape(string(b))
		switch runtime.GOOS {
		case "windows":
			return exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", link).Start()
		case "darwin":
			return exec.CommandContext(ctx, "open", link).Run()
		default:
			return exec.CommandContext(ctx, "xdg-open", link).Run()
		}
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, string(t), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("report returned status %d", res.StatusCode)
	}
	return nil
}

// DesktopReview defaults to no, including if no dialog helper is available.
func DesktopReview(destination, summary string) bool {
	action := "Send this summary to " + destination + "?"
	if ReportTarget(destination).isRepository() {
		action = "Open a GitHub issue draft for " + destination + " with this summary? GitHub will receive the text."
	}
	msg := "The game closed unexpectedly.\n" + action + "\n\n" + summary
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("zenity"); err == nil {
			return exec.Command("zenity", "--question", "--no-markup", "--default-cancel", "--text", msg).Run() == nil
		}
		return exec.Command("kdialog", "--yesno", msg, "--defaultno").Run() == nil
	case "darwin":
		return exec.Command("osascript", "-e", `on run argv
 display dialog (item 1 of argv) buttons {"Cancel","Continue"} default button "Cancel" cancel button "Cancel"
 end run`, msg).Run() == nil
	case "windows":
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `Add-Type -AssemblyName System.Windows.Forms; if ([Windows.Forms.MessageBox]::Show($env:TROGON_REVIEW,'Crash report','YesNo','Question','Button2') -ne 'Yes') {exit 1}`)
		cmd.Env = append(os.Environ(), "TROGON_REVIEW="+msg)
		return cmd.Run() == nil
	}
	return false
}
