package studio

import (
	"fmt"
	"image"
	"os/exec"
	"runtime"
	"strings"

	theme "github.com/trogonengine/trogon/ui/style/studio"
)

// manualSite holds the docs of every repository. It is built from their
// Markdown files: docs/a_b.md of this one becomes editor/a-b/ there.
const manualSite = "https://trogonengine.github.io/docs/editor/"

// A manualPage is a file of docs/ without .md, and the anchor of a heading.
type manualPage struct{ file, heading string }

func (m manualPage) address() string {
	s := manualSite + strings.ToLower(strings.ReplaceAll(m.file, "_", "-")) + "/"
	if m.heading != "" {
		s += "#" + m.heading
	}
	return s
}

var manualStart = manualPage{"getting-started", ""}

// manualPages has the page of every panel, by its title. A test checks that
// each file and heading is there.
var manualPages = map[string]manualPage{
	"Hierarchy":        {"getting-started", "objects"},
	"Found":            {"getting-started", "objects"},
	"Inspector":        {"getting-started", "components"},
	"Details":          {"getting-started", "components"},
	"Assets":           {"getting-started", "assets"},
	"Asset sources":    {"getting-started", "assets"},
	"Problems":         {"getting-started", "problems-and-log"},
	"Log":              {"getting-started", "problems-and-log"},
	"Live plugins":     {"getting-started", "try-live-reload"},
	"Graph":            {"getting-started", "generated-content"},
	"Studio settings":  {"getting-started", "settings"},
	"Project settings": {"project-settings", ""},
	"GPU passes":       {"gpu-passes", ""},
	"Screens":          {"screens", ""},
	"Layout":           {"layout", "in-studio"},
	"Route comparison": {"2d", "compare-two-routes"},
	"Nodes":            {"material-graph", ""},
	"Surface":          {"material-graph", ""},

	"Gameplay graph": {"gameplay", "inspect-a-rule-in-studio"},
	"Test results":   {"gameplay", "test-a-sequence-of-inputs"},
	"Rule review":    {"gameplay", "review-a-proposed-edit"},

	"Character":         {"characters", "in-studio"},
	"Dialogue":          {"characters", "author-dialogue"},
	"Motion clips":      {"characters", "import-motion"},
	"Rig slots":         {"characters", "edit-the-rig"},
	"Slot":              {"characters", "edit-the-rig"},
	"Joints":            {"characters", "edit-the-skeleton"},
	"Affected":          {"characters", "edit-the-skeleton"},
	"Skeleton":          {"characters", "edit-the-skeleton"},
	"Keyframes":         {"clip-edit", "work-with-keyframes"},
	"Body keys":         {"characters", "edit-body-keys"},
	"Face keys":         {"characters", "edit-face-keys"},
	"References":        {"characters", "review-a-reimport"},
	"Reimport":          {"characters", "review-a-reimport"},
	"Character preview": {"characters", "review-a-reimport"},
	"Camera":            {"character-preview", "save-expressions-and-frame-a-portrait"},
	"Lighting":          {"character-preview", "adjust-preview-lighting"},
	"States":            {"animation-graph", "author-a-machine"},
	"Transitions":       {"animation-graph", "author-a-machine"},
	"Inputs":            {"animation-graph", "author-a-machine"},
}

// plainTitle is a title without the count that some panels put behind it.
func plainTitle(title string) string {
	title, _, _ = strings.Cut(title, "  ")
	title, _, _ = strings.Cut(title, " (")
	return title
}

// manualFor finds the page of a panel. Some panels are named after what they
// show; for those the open tool decides.
func (e *studio) manualFor(title string) manualPage {
	c := &e.char
	if c.on {
		switch {
		case c.reimport != nil:
			title = "Reimport"
		case c.machine != nil:
			title = "States"
		case c.pose != nil && title != "Keyframes" && c.pose.expression != nil:
			title = "Face keys"
		case c.pose != nil && title != "Keyframes":
			title = "Body keys"
		case title == "Inspector":
			title = "Character"
		}
	}
	if title == "Camera" && !c.on {
		return manualPage{"getting-started", "cameras"}
	}
	if m, ok := manualPages[title]; ok {
		return m
	}
	return manualStart
}

// helpPrefix keeps the button among the controls that an open tool leaves on.
func (e *studio) helpPrefix(title string) string {
	switch {
	case title == "Live plugins":
		return "worker/"
	case title == "Problems" || title == "Log":
		return "output/"
	case e.compare.run != nil:
		return "compare/"
	case e.char.machine != nil:
		return "machine/"
	case e.char.reimport != nil:
		return "reimport/"
	}
	return ""
}

const helpSize = 20

// help draws the button that opens the manual at the page of a panel. It
// starts at x and stands in the middle of y. It returns where it ends.
func (p painter) help(x, y int, title string) int {
	title = plainTitle(title)
	r := image.Rect(x, y-helpSize/2, x+helpSize, y+helpSize/2)
	ink := uint32(theme.Quiet)
	if p.over(r) {
		p.box(r, helpSize/2, theme.Raised, theme.Bevel)
		ink = theme.Bright
	}
	p.put(r, "?", theme.Small, ink, true, alignMid)
	page := p.e.manualFor(title)
	p.register(r, button{name: "Help: " + title, field: p.e.helpPrefix(title) + "help/" + title, tip: "Open the manual page about this in the browser", do: func() { p.e.openManual(page) }})
	return r.Max.X
}

// openManual hands the address to the browser. Only a press leads here.
func (e *studio) openManual(m manualPage) {
	open := e.browse
	if open == nil {
		open = openAddress
	}
	if err := open(m.address()); err != nil {
		e.fail(fmt.Errorf("the browser did not open. Go to %s: %w", m.address(), err))
		return
	}
	e.status = "The manual opens in your browser    /    " + m.address()
	e.painted = image.Point{}
}

func openAddress(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
