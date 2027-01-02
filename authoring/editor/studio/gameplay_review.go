package studio

import (
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type ruleReview struct {
	proposal rulechange.Proposal
	targets  []rulechange.Target
	byID     map[uuid.UUID]int
	active   int
	changes  []rulePair
	at       int
	page     int
	current  bool
}

// A missing side is -1. Match unmodified lines first, so inserting a rule
// doesn't make every following rule appear to have changed.
type rulePair struct{ before, after int }

func ruleDiff(a, b []string) []rulePair {
	var common [gameplay.MaxNodes + 1][gameplay.MaxNodes + 1]int
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = 1 + common[i+1][j+1]
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var result []rulePair
	for i, j := 0, 0; i < len(a) || j < len(b); {
		if i < len(a) && j < len(b) && a[i] == b[j] {
			i++
			j++
			continue
		}
		if i < len(a) && j < len(b) && common[i][j] == common[i+1][j+1] {
			result = append(result, rulePair{i, j})
			i++
			j++
		} else if j == len(b) || i < len(a) && common[i][j] == common[i+1][j] {
			result = append(result, rulePair{i, -1})
			i++
		} else {
			result = append(result, rulePair{-1, j})
			j++
		}
	}
	return result
}

func (e *studio) openRuleReview() error {
	change, err := rulechange.Load(e.scene.Document.Source().Path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no proposal found. Run logic propose -stage first")
	}
	if err != nil {
		return err
	}
	targets, err := change.Resolve(e.store())
	if err != nil {
		return err
	}
	r := &ruleReview{proposal: change, targets: targets, byID: make(map[uuid.UUID]int, len(targets))}
	for i, t := range targets {
		r.byID[t.ID] = i
	}
	if err := e.checkReviewTargets(targets, false); err != nil {
		return err
	}
	e.selectReviewTarget(r, 0)
	ports := gameplay.SignalChannels(e.logic.nodes)
	e.logic.mapView = len(targets) > 1 && ports.Sends|ports.Listens != 0
	e.status = "Reviewing proposal    /    Scene unchanged"
	return nil
}

// All targets must be inspectable. Check locks for the whole group
// before sending the first command to the document.
func (e *studio) checkReviewTargets(targets []rulechange.Target, apply bool) error {
	visible := make(map[uuid.UUID]string, len(e.nodes))
	for _, n := range e.nodes {
		if n.key == "" {
			visible[n.id] = n.name
		}
	}
	st := e.store()
	for _, t := range targets {
		name, ok := visible[t.ID]
		if !ok {
			return fmt.Errorf("proposal target %s is outside this view", t.ID)
		}
		if apply {
			obj, _ := st.Lookup(t.ID)
			if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
				return fmt.Errorf("unlock %s before applying the proposal", name)
			}
		}
	}
	return nil
}

func (r *ruleReview) index(id uuid.UUID) int {
	if i, ok := r.byID[id]; ok {
		return i
	}
	return -1
}

func (e *studio) selectReviewTarget(r *ruleReview, index int) {
	t := r.targets[index]
	for i, n := range e.nodes {
		if n.id != t.ID || n.key != "" {
			continue
		}
		e.pick(i, false)
		r.active, r.page = index, 0
		change := r.proposal[index]
		r.changes = ruleDiff(change.Before, change.After)
		e.logic = logicPanel{id: t.ID, doc: e.scene.Document, review: r, mapView: e.logic.mapView}
		e.logic.showChange(0, r.current)
		e.focusPicked()
		e.remember()
		return
	}
	e.fail(fmt.Errorf("proposal target is outside this view"))
}

func (ui *logicPanel) showChange(at int, current bool) {
	r := ui.review
	if at != r.at {
		r.page = 0
	}
	r.at, r.current = at, current
	pair := r.changes[at]
	target, change := r.targets[r.active], r.proposal[r.active]
	ui.route.channel, ui.route.page = 0, 0
	data, line, other, ref := target.Proposed, pair.after, change.Before, pair.before
	if current {
		data, line, other, ref = target.Base, pair.before, change.After, pair.after
	}
	ui.loadRules(data)
	ui.selected = max(0, slices.Index(ui.line, line))
	// Focus the changed action inside a conditional, skipping intact
	// operations such as the guard and an unmodified branch.
	if line >= 0 && ref >= 0 {
		nodes, mapping, err := gameplay.CompileMapped(other)
		if err != nil {
			return
		}
		j := slices.Index(mapping, ref)
		for i := ui.selected; i < len(ui.line) && ui.line[i] == line; i++ {
			if j < 0 || j >= len(nodes) || mapping[j] != ref || nodes[j] != ui.nodes[i] {
				ui.selected = i
				break
			}
			j++
		}
	}
}

// Re-read before any test or edit. The agent may have replaced the file
// or the author may have edited the target during review.
func (e *studio) reviewedProposal(r *ruleReview, apply bool) (rulechange.Proposal, error) {
	change, err := rulechange.Load(e.scene.Document.Source().Path)
	if err != nil {
		return nil, err
	}
	targets, err := change.Resolve(e.store())
	if err != nil {
		return nil, err
	}
	if !slices.Equal(targets, r.targets) {
		return nil, fmt.Errorf("proposal changed. Cancel and review again")
	}
	if err := e.checkReviewTargets(targets, apply); err != nil {
		return nil, err
	}
	return change, nil
}

func (e *studio) useRuleReview(r *ruleReview, test bool) error {
	if !e.logicOpen() || e.logic.review != r || e.play != nil || e.logic.id != r.targets[r.active].ID {
		return fmt.Errorf("reopen the rule review")
	}
	change, err := e.reviewedProposal(r, !test)
	if err != nil {
		return err
	}
	id, targets := e.logic.id, r.targets
	if test {
		e.route, e.walk = nil, nil
		if err := e.toggle(); err != nil {
			return err
		}
		if err := change.Preview(e.play.Store()); err != nil {
			_ = e.toggle()
			return err
		}
		saved := e.logic
		saved.sceneView = false
		e.reviewReturn = &saved
		e.logic = logicPanel{id: id, doc: saved.doc, mapView: saved.mapView}
		e.held = true
		e.refresh(id)
		e.status = "Testing proposal    /    Step or resume    /    Stop to return to review"
		return nil
	}
	cmds := make([]core.Command, len(targets))
	for i, t := range targets {
		cmds[i] = core.SetField(t.ID, gameplay.GraphComponentID, 1, core.ArrayValue(t.Proposed))
	}
	if err := e.scene.Document.Edit("Apply gameplay proposal", cmds...); err != nil {
		return err
	}
	e.logic = logicPanel{id: id, doc: e.scene.Document}
	e.refresh(id)
	e.status = "Applied proposal    /    Ctrl+Z to undo    /    Ctrl+S to save"
	return nil
}

func (e *studio) paintRuleReview(p painter, dock image.Rectangle, r *ruleReview) {
	ui := &e.logic
	ui.editing, ui.wire = false, 0
	target, change := r.targets[r.active], r.proposal[r.active]
	if r.current {
		ui.loadRules(target.Base)
	} else {
		ui.loadRules(target.Proposed)
	}
	e.paintLogicCanvas(p, e.viewRect(p.size), nil)
	x, z := dock.Min.X+pad, dock.Max.X-pad
	mid := (x + z) / 2
	y := p.panel(dock, "Rule review", "")
	btn := func(box image.Rectangle, key, label string, off bool, do func()) {
		p.button(box, action{label: label, primary: key == "apply", off: off}, button{field: "gameplay/" + key, do: func() {
			if e.logicOpen() && ui.review == r && ui.id == target.ID && e.play == nil {
				do()
			}
		}})
	}
	btn(image.Rect(z-69, dock.Min.Y+6, z, y-6), "cancel", "Cancel", false, func() {
		*ui = logicPanel{id: ui.id, doc: ui.doc}
		e.status = "Review closed    /    Scene unchanged"
	})
	y += 12
	applyLabel := "Apply"
	if len(r.targets) > 1 {
		applyLabel = "Apply all"
		btn(image.Rect(x, y, x+30, y+ctlH), "prev-target", "‹", r.active == 0, func() { e.selectReviewTarget(r, r.active-1) })
		btn(image.Rect(z-30, y, z, y+ctlH), "next-target", "›", r.active+1 == len(r.targets), func() { e.selectReviewTarget(r, r.active+1) })
		p.put(image.Rect(x+32, y, z-32, y+ctlH), fmt.Sprintf("%d/%d  ·  %s", r.active+1, len(r.targets), e.current().name), theme.Small, theme.Bright, true, alignMid)
		y += ctlH + 8
	}
	if len(r.changes) > 1 {
		btn(image.Rect(x, y, x+30, y+ctlH), "prev-change", "‹", r.at == 0, func() { ui.showChange(r.at-1, r.current) })
		btn(image.Rect(z-30, y, z, y+ctlH), "next-change", "›", r.at+1 == len(r.changes), func() { ui.showChange(r.at+1, r.current) })
		p.put(image.Rect(x+31, y, z-31, y+ctlH), fmt.Sprintf("Change %d / %d", r.at+1, len(r.changes)), theme.Small, theme.Bright, true, alignMid)
		y += ctlH + 14
	} else if len(r.targets) == 1 {
		y = p.heading(dock, y, e.current().name, "1 change") + 4
	}
	bottom := dock.Max.Y - pad - ctlH
	checkY := bottom - ctlH - 6
	pair := r.changes[r.at]
	var before, after []string
	if pair.before >= 0 {
		before = strings.Fields(change.Before[pair.before])
	}
	if pair.after >= 0 {
		after = strings.Fields(change.After[pair.after])
	}
	// Reserve room to page through even the longest allowed rule.
	lines := max(1, (checkY-y-3*ctlH-68)/34)
	pages := 1
	side := func(key, label string, current bool, words, other []string, line int, color uint32) {
		if line >= 0 {
			label += fmt.Sprintf("  ·  Rule %d", line+1)
		}
		box := image.Rect(x, y, z, y+ctlH)
		btn(box, key, label, false, func() { ui.showChange(r.at, current) })
		if r.current == current {
			p.fill(image.Rect(x+4, y+ctlH-2, z-4, y+ctlH), color)
		}
		y += ctlH + 9
		if line >= 0 {
			rows := paintReviewWords(p, x+10, z, y, words, other, color, r.page, lines)
			pages = max(pages, (rows+lines-1)/lines)
			end := y + 17*max(1, min(lines, rows-r.page*lines))
			if rows <= r.page*lines {
				p.text(image.Rect(x+10, y, z, end), "End of rule", theme.Small, theme.Quiet, false)
			}
			p.fill(image.Rect(x, y+2, x+2, end-2), color)
			y = end
		} else {
			p.text(image.Rect(x+10, y, z, y+17), "No rule", theme.Small, theme.Quiet, false)
			y += 17
		}
		y += 19
	}
	side("current", "Current", true, before, after, pair.before, theme.Danger)
	side("proposed", "Proposed", false, after, before, pair.after, theme.Jade)
	if pages > 1 || r.page != 0 {
		label := fmt.Sprintf("More text  ·  %d / %d", r.page+1, pages)
		if r.page+1 >= pages {
			label = "Back to first line"
		}
		btn(image.Rect(x, y, z, y+ctlH), "more-text", label, false, func() { r.page = (r.page + 1) % pages })
		y += ctlH + 6
	}
	if y+56 < checkY {
		hint := "Test the proposal in Play. Stop to return here."
		if len(r.targets) > 1 {
			hint = fmt.Sprintf("Test or apply all %d graphs together. Undo restores them in one step.", len(r.targets))
		}
		p.paragraph(x, z, y+4, hint, theme.Quiet, 3)
	}
	testLabel := "Check proposed"
	if r.current {
		testLabel = "Check current"
	}
	btn(image.Rect(x, checkY, z, checkY+ctlH), "checks", testLabel, false, e.openGameplayChecks)
	use := func(test bool) {
		if err := e.useRuleReview(r, test); err != nil {
			e.fail(err)
		}
	}
	btn(image.Rect(x, bottom, mid-2, bottom+ctlH), "try", "Test copy", false, func() { use(true) })
	btn(image.Rect(mid+2, bottom, z, bottom+ctlH), "apply", applyLabel, false, func() { use(false) })
}

// Mark changed arguments in place. For insertions and deletions keep
// the shared prefix and suffix neutral. A long label may span rows.
func paintReviewWords(p painter, x, z, y int, words, other []string, color uint32, page, lines int) int {
	first, last := 0, len(words)
	for first < min(len(words), len(other)) && words[first] == other[first] {
		first++
	}
	for j := len(other) - 1; last > first && j >= first && words[last-1] == other[j]; j-- {
		last--
	}
	at, row := x, 0
	for i, word := range words {
		changed := i >= first && i < last && (len(words) != len(other) || word != other[i])
		ink := uint32(theme.Soft)
		if changed {
			ink = color
		}
		for word != "" {
			if at > x && at+p.width(word, theme.Small, changed) > z {
				row++
				at = x
			}
			part := word
			for p.width(part, theme.Small, changed) > z-at {
				_, n := utf8.DecodeLastRuneInString(part)
				if n == len(part) {
					break
				}
				part = part[:len(part)-n]
			}
			if offset := row - page*lines; offset >= 0 && offset < lines {
				top := y + 17*offset
				p.text(image.Rect(at, top, z, top+17), part, theme.Small, ink, changed)
			}
			at += p.width(part, theme.Small, changed) + 3
			word = word[len(part):]
		}
	}
	return row + 1
}
