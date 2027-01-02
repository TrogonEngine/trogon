package studio

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The keys that the three key handlers take and the table leaves out, each
// with its reason.
var untabled = map[string]string{
	"execute KeyEscape":      "cancels, never changes",
	"execute KeyLeft":        "pages of a panel, and move.left",
	"execute KeyRight":       "pages of a panel, and move.right",
	"characterKey KeyEscape": "stops the audition",
	"characterKey KeyDown":   "a second key for the next slot",
	"characterKey Key3":      "the end of a range",
	"designKey KeyEscape":    "stops the preview",
}

// TestCommandTableMatchesKeys reads the code that handles the keys: a key
// that is added there has to be in the table, or the lists would miss it.
func TestCommandTableMatchesKeys(t *testing.T) {
	values := map[string]platform.Key{
		"keyCharacter": keyCharacter, "keyFlat": keyFlat, "keyCanvas": keyCanvas, "keyRegenerate": keyRegenerate, "keyLockRoom": keyLockRoom, "keyDrop": keyDrop,
		"KeyC": platform.KeyC, "KeyX": platform.KeyX, "KeyV": platform.KeyV, "KeyI": platform.KeyI, "KeyS": platform.KeyS, "KeyZ": platform.KeyZ, "KeyY": platform.KeyY,
		"KeyTab": platform.KeyTab, "KeyN": platform.KeyN, "KeyG": platform.KeyG, "KeyP": platform.KeyP, "KeyB": platform.KeyB, "KeyD": platform.KeyD, "KeyR": platform.KeyR,
		"KeyLeftBracket": platform.KeyLeftBracket, "KeyRightBracket": platform.KeyRightBracket, "KeyDelete": platform.KeyDelete, "KeyF": platform.KeyF, "KeyL": platform.KeyL,
		"KeyPageUp": platform.KeyPageUp, "KeyPageDown": platform.KeyPageDown, "KeyUp": platform.KeyUp, "KeyDown": platform.KeyDown, "KeyLeft": platform.KeyLeft, "KeyRight": platform.KeyRight,
		"KeyQ": platform.KeyQ, "KeyE": platform.KeyE, "KeyMinus": platform.KeyMinus, "KeyEqual": platform.KeyEqual, "KeyPeriod": platform.KeyPeriod, "KeyComma": platform.KeyComma,
		"KeyH": platform.KeyH, "KeyJ": platform.KeyJ, "KeyK": platform.KeyK, "KeyM": platform.KeyM, "KeyEnter": platform.KeyEnter, "Key1": platform.Key1,
	}
	wheres := map[string]views4{"execute": inScene, "designKey": inDesign, "characterKey": inCharacter}
	for file, name := range map[string]string{"studio.go": "execute", "designer.go": "designKey", "character.go": "characterKey"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != name {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok || !strings.HasPrefix(id.Name, "Key") && !strings.HasPrefix(id.Name, "key") || id.Name == "key" || id.Name == "Key" || id.Name == "keyPlay" {
					return true
				}
				if untabled[name+" "+id.Name] != "" {
					return true
				}
				key, known := values[id.Name]
				if !known {
					if strings.HasPrefix(id.Name, "Key") {
						t.Errorf("%s takes %s: add it to newCommandTable", name, id.Name)
					}
					return true
				}
				seen++
				for i := range commandTable {
					if c := &commandTable[i]; c.where&wheres[name] != 0 && c.key.key == key {
						return true
					}
				}
				t.Errorf("%s takes %s: no command in the table has it", name, id.Name)
				return true
			})
		}
		if seen < 5 {
			t.Fatal("found no keys in", name)
		}
	}
}

func TestCommandTableHasNoClash(t *testing.T) {
	ids := map[string]bool{}
	for i := range commandTable {
		c := &commandTable[i]
		if ids[c.id] || c.id == "" || c.label == "" || c.group == "" || c.where == 0 || strings.ContainsAny(c.id, " |") {
			t.Error("bad entry", c.id)
		}
		ids[c.id] = true
		if c.run == nil && c.key.key == 0 {
			t.Error(c.id, "has nothing to run")
		}
		if back, err := parseChord(c.key.String()); err != nil || back != c.key {
			t.Error(c.id, c.key, back, err)
		}
		for j := range commandTable[:i] {
			if o := &commandTable[j]; c.key.key != 0 && o.shares(c) && o.key == c.key {
				t.Errorf("%s and %s both have %s", o.id, c.id, c.key)
			}
		}
	}
}

// writable lets a test change settings, in memory only.
func writable(e *studio) {
	if e.prefs == nil {
		s := DefaultSettings()
		e.prefs = &s
	}
	e.apply = func(Settings) (Feeds, error) { return Feeds{}, nil }
}

func clickField(t *testing.T, e *studio, field string) {
	t.Helper()
	e.paint(testSize)
	for _, b := range e.buttons {
		if b.field == field {
			e.hit(center(b.bounds), testSize, false)
			return
		}
	}
	t.Fatal("missing control", field)
}

func typeSheet(e *studio, text string) {
	for _, r := range text {
		e.sheetText(r)
	}
	e.paint(testSize)
}

func TestCommandSearch(t *testing.T) {
	e := hierarchyStudio(t)
	var ran int
	if err := e.commands.Register(extension.Command{ID: "test.count", Label: "Count things", Run: func(extension.Context) error { ran++; return nil }}); err != nil {
		t.Fatal(err)
	}
	e.access.shift = true
	if !e.pressKey(platform.KeyP, true) || e.sheet == nil {
		t.Fatal("Ctrl+Shift+P did not open the search")
	}
	e.access.shift = false
	if e.pressKey(platform.KeyDelete, false) || len(e.nodes) != 4 {
		t.Fatal("a key reached the scene behind the search")
	}
	typeSheet(e, "count")
	e.sheetKey(platform.KeyEnter, false)
	if ran != 1 || e.sheet != nil {
		t.Fatal("extension command", ran)
	}

	e.openCommands()
	typeSheet(e, "graph bake")
	row := e.sheet.all[0]
	if row.label != "Bake the graph into the scene" || row.off == "" {
		t.Fatalf("%+v", row)
	}
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("a command that is off must say why")
	}
	e.sheetKey(platform.KeyBackspace, true)
	typeSheet(e, "duplicate")
	n := len(e.nodes)
	selectObjects(t, e, 4)
	e.sheetKey(platform.KeyEnter, false)
	if len(e.nodes) != n+1 {
		t.Fatal("not duplicated", e.status)
	}
	e.execute(platform.KeyZ, true)
	if len(e.nodes) != n {
		t.Fatal("more than one undo step")
	}
}

func TestChangeShortcut(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	if !e.typedKey('?') || e.sheet == nil || e.sheet.name != "shortcuts" {
		t.Fatal("? did not open the shortcuts")
	}
	press := func(key platform.Key, ctrl, shift bool) {
		t.Helper()
		e.access.shift = shift
		e.sheetKey(key, ctrl)
		e.access.shift = false
		e.paint(testSize)
	}
	typeSheet(e, "duplicate")
	press(platform.KeyEnter, false, false)
	press(platform.KeyG, true, false) // Group has it
	if !strings.Contains(e.sheet.problem, "Group") || e.prefs.Shortcuts != "" {
		t.Fatal("clash not refused:", e.sheet.problem, e.prefs.Shortcuts)
	}
	press(platform.KeyEscape, false, false)
	if e.sheet == nil || e.sheet.listen != nil {
		t.Fatal("Esc must only stop the change")
	}
	press(platform.KeyEnter, false, false)
	press(platform.KeyK, true, false)
	e.sheetText('k')
	if e.prefs.Shortcuts != "edit.duplicate Ctrl+K" || e.sheet.text != "duplicate" {
		t.Fatal(e.prefs.Shortcuts, e.sheet.text)
	}
	e.closeSheet()

	n := len(e.nodes)
	selectObjects(t, e, 4)
	if !e.pressKey(platform.KeyD, true) || len(e.nodes) != n {
		t.Fatal("the old key still works")
	}
	if !e.pressKey(platform.KeyK, true) || len(e.nodes) != n+1 {
		t.Fatal("the new key does nothing")
	}
	if got := e.keyText("Ctrl+D"); got != "Ctrl+K" {
		t.Fatal("label", got)
	}
	if e.pressKey(platform.KeyZ, true) {
		t.Fatal("an unchanged key must go to execute")
	}
	e.execute(platform.KeyZ, true)

	// Taking a key leaves the other command without one.
	list := e.commandList()
	dup, group := findCommand(list, "edit.duplicate"), findCommand(list, "edit.group")
	e.openShortcuts()
	typeSheet(e, "duplicate")
	press(platform.KeyEnter, false, false)
	press(platform.KeyG, true, false)
	press(platform.KeyG, true, false)
	if e.keyOf(dup).String() != "Ctrl+G" || e.keyOf(group).String() != "" {
		t.Fatal(e.prefs.Shortcuts)
	}
	clickField(t, e, "sheet/shortcuts/edit.duplicate/undo")
	if e.keyOf(dup).String() != "Ctrl+D" {
		t.Fatal("reset", e.prefs.Shortcuts)
	}
	clickField(t, e, "sheet/foot/Reset all")
	if e.prefs.Shortcuts != "" || e.keyOf(group).String() != "Ctrl+G" {
		t.Fatal("reset all", e.prefs.Shortcuts)
	}
}

// A command for every view takes its key from the command of each view.
func TestShortcutTakenInEveryView(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	list := e.commandList()
	ctrlN := chord{key: platform.KeyN, ctrl: true}
	owners := func() (ids []string) {
		for i := range list {
			if e.keyOf(&list[i]) == ctrlN {
				ids = append(ids, list[i].id)
			}
		}
		return ids
	}
	before := owners()
	if len(before) < 3 {
		t.Fatalf("Ctrl+N belongs to %v; the test needs a key of several views", before)
	}
	press := func(key platform.Key, ctrl bool) {
		e.sheetKey(key, ctrl)
		e.paint(testSize)
	}
	e.openShortcuts()
	typeSheet(e, "problems")
	press(platform.KeyEnter, false)
	press(platform.KeyN, true)
	if want := fmt.Sprintf(" and %d more have Ctrl+N", len(before)-1); !strings.Contains(e.sheet.problem, want) || e.prefs.Shortcuts != "" {
		t.Fatalf("asked %q, stored %q", e.sheet.problem, e.prefs.Shortcuts)
	}
	press(platform.KeyN, true)
	if got := owners(); !slices.Equal(got, []string{"view.problems"}) {
		t.Fatalf("Ctrl+N belongs to %v", got)
	}
	// The other way round only Problems has to give it back.
	if msg := e.resetShortcut(list, findCommand(list, "add.tile")); msg != "" {
		t.Fatal(msg)
	}
	if got := owners(); !slices.Equal(got, []string{"add.tile"}) {
		t.Fatalf("after a reset Ctrl+N belongs to %v", got)
	}
}

func TestShortcutsStayOutOfText(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.prefs.Shortcuts = "edit.duplicate K"
	e.beginFind()
	if e.typedKey('?') || e.pressKey(platform.KeyK, false) || e.sheet != nil {
		t.Fatal("a shortcut fired while typing")
	}
	e.clearFind()
	e.tree.typing = false
	n := len(e.nodes)
	selectObjects(t, e, 4)
	if !e.pressKey(platform.KeyK, false) || len(e.nodes) != n+1 {
		t.Fatal("plain key")
	}
}

func TestFunctionKeysShareOneList(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	list := e.commandList()
	play, dup := findCommand(list, "play.toggle"), findCommand(list, "edit.duplicate")
	f := func(n int) chord { return chord{key: platform.KeyF1 + platform.Key(n-1)} }
	if !slices.Equal(e.keyHolders(list, dup, f(5)), []*command{play}) {
		t.Fatal("F5 belongs to Play")
	}
	if msg := e.setShortcut(play, f(8)); msg != "" || e.prefs.PlayKey != 8 || e.prefs.Shortcuts != "" {
		t.Fatal(msg, e.prefs.PlayKey)
	}
	if msg := e.setShortcut(dup, f(8)); msg == "" {
		t.Fatal("one key with two meanings was stored")
	}
	e.prefsFailed = false
	if msg := e.setShortcut(dup, f(5)); msg != "" {
		t.Fatal(msg)
	}
	n := len(e.nodes)
	selectObjects(t, e, 4)
	e.functionShortcut(platform.KeyF1 + 4)
	if len(e.nodes) != n+1 || e.play != nil {
		t.Fatal("F5 must duplicate now")
	}
	for _, bad := range []string{"edit.copy Ctrl+Nope", "| ", "edit.copy F8"} {
		s := *e.prefs
		if s.Shortcuts = bad; s.validate() == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestIconTips(t *testing.T) {
	e := hierarchyStudio(t)
	e.paint(testSize)
	i := slices.IndexFunc(e.buttons, func(b button) bool { return b.name == "Undo" })
	e.hover(center(e.buttons[i].bounds))
	now := time.Now()
	e.paint(testSize)
	e.stepTip(now, false)
	e.stepTip(now.Add(time.Second), false)
	if !e.tips.shown || e.tips.at.text != "Undo" || e.tips.at.keys != "Ctrl+Z" {
		t.Fatalf("%+v", e.tips.at)
	}
	e.paint(testSize)
	e.hover(image.Pt(testSize.X/2, testSize.Y/2))
	e.paint(testSize)
	e.stepTip(now.Add(2*time.Second), false)
	if e.tips.shown {
		t.Fatal("the tip stays")
	}
}

// A function key with a modifier is a shortcut of its own, whatever the key
// alone does.
func TestFunctionKeyWithModifier(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	duplicate := findCommand(e.commandList(), "edit.duplicate")
	for _, key := range []chord{{key: keyPlay, ctrl: true}, {key: keyPlay, shift: true}, {key: keyPlay, alt: true}} {
		if msg := e.setShortcut(duplicate, key); msg != "" {
			t.Fatal(msg)
		}
		n := len(e.nodes)
		selectObjects(t, e, 4)
		e.ctrl, e.access.shift, e.alt = key.ctrl, key.shift, key.alt
		e.functionShortcut(key.key)
		if len(e.nodes) != n+1 || e.play != nil {
			t.Fatalf("%s: %d objects, want %d; playing %v; %s", key, len(e.nodes), n+1, e.play != nil, e.status)
		}
	}
	e.dropModifiers()
	e.functionShortcut(keyPlay)
	if e.play == nil {
		t.Fatal("the key alone", e.status)
	}
	e.functionShortcut(keyPlay)
}

// The arrows on the Shortcuts page pass over the keys of commands.
func TestFunctionKeyArrowsSkipCommands(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	if msg := e.useKeyPreset(keyPresets[1]); msg != "" { // F3 finds a command
		t.Fatal(msg)
	}
	e.toggleSettings()
	e.page = 6
	for _, want := range []int{1, 4, 6} { // F2 renames, F5 plays
		clickField(t, e, "settings/save-key/add")
		if e.prefs.SaveKey != want {
			t.Fatalf("F%d, want F%d: %s", e.prefs.SaveKey, want, e.prefsMessage)
		}
	}
	for _, want := range []int{4, 1, 0} {
		clickField(t, e, "settings/save-key/minus")
		if e.prefs.SaveKey != want {
			t.Fatalf("back to F%d, want F%d: %s", e.prefs.SaveKey, want, e.prefsMessage)
		}
	}
}

// Text and the key after it can come in one frame, before the list is painted
// again.
func TestSearchKeyInTheFrameOfTheText(t *testing.T) {
	e := hierarchyStudio(t)
	ran := ""
	for _, id := range []string{"near", "far"} {
		if err := e.commands.Register(extension.Command{ID: "test." + id, Label: "Zebra " + id, Run: func(extension.Context) error { ran = id; return nil }}); err != nil {
			t.Fatal(err)
		}
	}
	for _, down := range []bool{false, true} {
		e.openCommands()
		e.paint(testSize)
		for _, r := range "zebra" {
			e.sheetText(r)
		}
		if down {
			e.sheetKey(platform.KeyDown, false)
		}
		ran = ""
		e.sheetKey(platform.KeyEnter, false)
		first := ran
		e.openCommands()
		e.paint(testSize)
		typeSheet(e, "zebra")
		if down {
			e.sheetKey(platform.KeyDown, false)
			e.paint(testSize)
		}
		ran = ""
		if e.sheetKey(platform.KeyEnter, false); ran == "" || first != ran {
			t.Fatalf("ran %q without a paint and %q with one", first, ran)
		}
	}
}
