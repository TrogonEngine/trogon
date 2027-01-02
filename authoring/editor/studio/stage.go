package studio

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The stage is the front of the character view: it shows a character of the
// project the way a player will see it, and plays its motions and lines. It
// never edits the preset. Build opens the panels that do.
type stage struct {
	build    bool   // the editing panels are in front
	revision uint64 // of everything the picture shows

	roster  []character.Entry
	group   string
	casts   map[string]*character.Cast // characters shown without editing
	looks   map[string]map[string]string
	asm     *character.Assembly // what the clips and the pose were made for
	clips   []character.ClipChoice
	note    string // why something is missing
	kind    string
	set     int
	page    int
	clip    int // into clips, -1 for none
	line    string
	body    bool // a line plays over the chosen motion
	loop    bool
	mute    bool
	playing bool
	speed   int
	at      time.Duration
	cycle   int // motions played through, so that blinks do not repeat with them
	pose    *character.Audition
	mate    *character.Audition
	voice   *speechTrack
	ticks   int

	compare string // the preset beside this one
	pair    pairMode
	face    string // the expression laid over the performance
	glance  int
	bind    int // the reference pose: 0 off, 1 from the front, 2 from the side

	tab, sub         int
	scroll           int
	scrollRoom       int
	picking          bool // the next card joins the comparison
	hidePanel, focus bool
	help             bool
	menu             bool

	scenery  int
	backdrop bool
	quality  int
	slow     int // seconds below the target rate
	reduced  int // steps that automatic quality took
	fps      int
	camera   stageCamera
	goal     stageCamera
	framing  string
	framed   bool
	spin     bool
	drag     *stageDrag

	thumbs  map[string]*image.RGBA
	failed  map[string]bool
	capture *figureCapture
	shot    bool // the capture is the person's, not a thumbnail
	sitter  string
	meshes  map[*character.Assembly]*characterMesh

	thumbSize image.Point // in pixels
}

type pairMode int

const (
	pairOff pairMode = iota
	pairCompare
	pairVersions
)

type stageDrag struct {
	last image.Point
	pan  bool
	bar  image.Rectangle // the scrubber, when it is what is dragged
}

var stageSpeeds = []float64{.25, .5, 1, 1.5, 2}

const (
	normalSpeed = 2
	clipPage    = 8
)

func newStage() *stage {
	return &stage{group: character.GroupMain, kind: character.KindIdle, clip: -1, body: true, loop: true, playing: true, speed: normalSpeed,
		backdrop: true, framing: "Body", casts: map[string]*character.Cast{}, looks: map[string]map[string]string{},
		thumbs: map[string]*image.RGBA{}, failed: map[string]bool{}}
}

// stageOn reports whether the stage is in front.
func (e *studio) stageOn() bool {
	c := &e.char
	return c.on && c.stage != nil && !c.stage.build && c.ed != nil && c.machine == nil && c.reimport == nil && c.rig == nil && c.pose == nil && c.clips == nil && c.draft == nil && c.aud == nil && e.play == nil && !e.design.on
}

func (st *stage) changed() { st.revision++ }

// onStage is the roster entry of the open preset.
func (e *studio) onStage() character.Entry {
	name := filepath.ToSlash(e.char.ed.Path())
	for _, en := range e.char.stage.roster {
		if en.Path == name {
			return en
		}
	}
	p := e.char.ed.Preset()
	return character.Entry{Path: name, ID: p.ID, Name: p.Name(), Group: orElse(p.Group, character.GroupMain), Version: max(1, p.Version)}
}

// enterStage reads what the project has to show.
func (e *studio) enterStage() {
	st := e.char.stage
	var err error
	if st.roster, err = character.Roster(e.root); err != nil {
		e.fail(err)
	}
	st.group = e.onStage().Group
	clear(st.casts)
	clear(st.failed)
	st.meshes = nil
	st.asm = nil
	st.sync(e)
}

// sync follows edits: a new assembly gets its own clips and performance, at
// the same place.
func (st *stage) sync(e *studio) {
	ed := e.char.ed
	asm := ed.Assembly()
	if st.asm == asm {
		return
	}
	var was character.ClipChoice
	if st.clip >= 0 && st.clip < len(st.clips) {
		was = st.clips[st.clip]
	}
	first := st.asm == nil
	st.asm, st.pose, st.clip, st.note = asm, nil, -1, ""
	st.changed()
	if asm == nil {
		st.clips = nil
		st.note = fmt.Sprint(ed.Problem())
		return
	}
	clips, err := ed.Clips()
	if err != nil {
		st.note = err.Error()
	}
	st.clips = slices.DeleteFunc(clips, func(c character.ClipChoice) bool {
		clip, err := ed.Cast().Clip(&c)
		return err != nil || !clip.Fits(asm)
	})
	for i, c := range st.clips {
		if c.Name == was.Name && c.Source == was.Source {
			st.clip = i
		}
	}
	if st.clip < 0 && first {
		// Something should move: an idle if there is one.
		for _, kind := range []string{character.KindIdle, character.KindMove, character.KindGesture} {
			if list := st.list(kind); len(list) > 0 && st.clip < 0 {
				st.clip, st.kind = list[0], kind
			}
		}
	}
	if _, ok := ed.Preset().Line(st.line); !ok {
		st.line = ""
	}
	delete(st.thumbs, e.onStage().Path)
	st.perform(e, false)
	if !st.framed {
		st.framed = true
		st.frame(e, st.framing, true)
	}
}

// list are the clips of a kind, in file order.
func (st *stage) list(kind string) []int {
	var out []int
	for i, c := range st.clips {
		if c.Kind() == kind {
			out = append(out, i)
		}
	}
	return out
}

// sets splits a kind by the file it comes from.
func (st *stage) sets(kind string) [][]int {
	var out [][]int
	var source string
	for _, i := range st.list(kind) {
		if len(out) == 0 || st.clips[i].Source != source {
			source = st.clips[i].Source
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], i)
	}
	return out
}

// perform prepares the chosen motion and line, for both characters.
func (st *stage) perform(e *studio, keep bool) {
	if !keep {
		st.at, st.cycle = 0, 0
	}
	st.closeVoice()
	st.pose, st.mate = nil, nil
	st.changed()
	make := func(c *character.Cast) (*character.Audition, error) {
		var clip *character.BodyClip
		if st.clip >= 0 && (st.line == "" || st.body) {
			var err error
			if clip, err = c.Clip(&st.clips[st.clip]); err != nil {
				return nil, err
			}
			if !clip.Fits(c.Assembly) {
				clip = nil
			}
		}
		line := st.line
		if _, ok := c.Preset.Line(line); !ok {
			line = ""
		}
		return c.Perform(line, clip)
	}
	cast := e.char.ed.Cast()
	if cast.Assembly == nil {
		return
	}
	var err error
	if st.pose, err = make(cast); err != nil {
		st.note = err.Error()
		e.fail(err)
		return
	}
	if mate := st.partner(e); mate != nil {
		if st.mate, err = make(mate); err != nil {
			e.fail(err)
		}
	}
	st.seek(st.at)
}

// partner is the character beside this one, or nil.
func (st *stage) partner(e *studio) *character.Cast {
	if st.pair == pairOff || st.compare == "" {
		return nil
	}
	c, err := st.cast(e, st.compare)
	if err != nil {
		e.fail(err)
		st.pair = pairOff
		return nil
	}
	return c
}

// cast is a character of the project: the open one as it is edited, another
// one as its file has it.
func (st *stage) cast(e *studio, name string) (*character.Cast, error) {
	if name == filepath.ToSlash(e.char.ed.Path()) {
		return e.char.ed.Cast(), nil
	}
	if c := st.casts[name]; c != nil {
		return c, nil
	}
	c, err := character.LoadCast(e.root, name)
	if err == nil {
		st.casts[name] = c
	}
	return c, err
}

// duration is how long the performance lasts before it stops or starts over.
func (st *stage) duration() time.Duration {
	if st.pose == nil {
		return 0
	}
	l := st.pose.Line()
	if st.line == "" && l.Clip != nil {
		return max(l.Clip.Duration(), time.Millisecond)
	}
	if st.line == "" {
		return 0
	}
	return l.Length
}

func (st *stage) seek(at time.Duration) {
	d := st.duration()
	st.at = max(0, min(at, d))
	at = st.at
	if d > 0 && at == d {
		at-- // a motion starts over at its end: show the last pose, not the first
	}
	for _, a := range []*character.Audition{st.pose, st.mate} {
		if a == nil {
			continue
		}
		t := at
		if st.line == "" {
			if d == 0 {
				d = a.Line().Length // standing still: only the eyes blink
			}
			t = (time.Duration(st.cycle)*d + at) % a.Line().Length
		}
		st.show(a, t)
	}
	st.changed()
}

// show poses a character for a time, with the chosen glance.
func (st *stage) show(a *character.Audition, at time.Duration) {
	a.Seek(at)
	a.Face.Eyes.Yaw += float64(st.glance) * .42
}

// tick is one step of the simulation clock.
func (st *stage) tick(e *studio, ticks int) {
	st.sync(e)
	st.ticks += ticks
	if st.ticks >= 60 {
		st.fps = e.figures.frames * 60 / st.ticks
		e.figures.frames, st.ticks = 0, 0
		st.adapt()
	}
	if st.moveCamera(ticks) {
		st.changed()
	}
	if !st.playing || st.pose == nil || st.bind != 0 || st.drag != nil && !st.drag.bar.Empty() {
		st.follow(e, false)
		return
	}
	step := time.Duration(float64(ticks) * stageSpeeds[st.speed] * float64(time.Second) / 60)
	d := st.duration()
	at := st.at + step
	jumped := false
	switch {
	case d == 0:
		// The base pose has no clip; let the blinks go on.
		const lap = time.Minute
		st.cycle = 0
		st.show(st.pose, (st.pose.Cursor()+step)%lap)
		if st.mate != nil {
			st.show(st.mate, st.pose.Cursor())
		}
		st.changed()
		return
	case at < d:
	case st.loop:
		st.cycle = (st.cycle + int(at/d)) % 100000
		at %= d
		jumped = true
	default:
		at, st.playing = d, false
		e.painted = image.Point{}
	}
	st.seek(at)
	st.follow(e, jumped)
	// The picture moves every frame. The clock in the panel need not.
	if st.revision%4 == 0 {
		e.painted = image.Point{}
	}
}

// follow keeps the voice with the picture. Speech is only played at its own
// speed.
func (st *stage) follow(e *studio, jumped bool) {
	audible := st.playing && !st.mute && st.speed == normalSpeed && st.line != "" && st.pose != nil && st.bind == 0
	if st.voice == nil {
		if !audible || e.win == nil || st.pose.Line().Audio == "" {
			return
		}
		st.voice = openSpeech(e.root, st.pose.Line(), speechDevice())
		jumped = true
		if st.voice.note != "" {
			e.status = st.voice.note
		}
	}
	t := st.voice
	if t.device == nil {
		return
	}
	if t.device.Lost() {
		st.closeVoice()
		st.voice = &speechTrack{note: "Silent (device lost)"}
		return
	}
	t.follow(st.at, audible, jumped)
}

func (st *stage) closeVoice() {
	if st.voice != nil && st.voice.device != nil {
		_ = st.voice.device.Close()
	}
	st.voice = nil
}

// adapt trades effects for frames when the picture falls behind.
func (st *stage) adapt() {
	if st.quality != 0 {
		st.reduced = st.quality - 1
		return
	}
	if !st.playing || st.fps == 0 || st.fps >= 27 {
		st.slow = 0
		return
	}
	if st.slow++; st.slow >= 3 && st.reduced < 2 {
		st.slow = 0
		st.reduced++
	}
}

var stageQualities = []string{"Auto", "High", "Medium", "Fast"}

func (st *stage) choose(e *studio, clip int) {
	st.clip, st.bind = clip, 0
	st.line, st.playing = "", true
	st.kind = character.KindGesture
	if clip >= 0 {
		st.kind = st.clips[clip].Kind()
		for i, set := range st.sets(st.kind) {
			if j := slices.Index(set, clip); j >= 0 {
				st.set, st.page = i, j/clipPage
			}
		}
	}
	st.perform(e, false)
	e.status = "Playing    /    " + st.title()
}

func (st *stage) title() string {
	name := "Base pose"
	if st.clip >= 0 && st.clip < len(st.clips) {
		name = st.clips[st.clip].Name
	}
	if st.line != "" {
		if !st.body || st.clip < 0 {
			return lineName(st.line)
		}
		return lineName(st.line) + " + " + name
	}
	return name
}

func lineName(id string) string { return humanize(strings.NewReplacer("-", " ", "_", " ").Replace(id)) }

// step goes to the clip before or after, within the set.
func (st *stage) step(e *studio, d int) {
	if st.line != "" && st.tab == 1 {
		lines := e.char.ed.Preset().Lines
		i := slices.IndexFunc(lines, func(l character.Line) bool { return l.ID == st.line })
		st.say(e, lines[(i+d+len(lines))%len(lines)].ID)
		return
	}
	sets := st.sets(st.kind)
	if len(sets) == 0 {
		return
	}
	st.set = min(st.set, len(sets)-1)
	list := sets[st.set]
	i := slices.Index(list, st.clip)
	if i < 0 && d < 0 {
		i = 0
	}
	st.choose(e, list[(i+d+len(list))%len(list)])
}

func (st *stage) say(e *studio, line string) {
	st.line, st.bind, st.playing = line, 0, true
	st.perform(e, false)
	e.status = "Playing    /    " + st.title()
}

func (st *stage) toggle() {
	st.playing = !st.playing
	if st.playing && !st.loop && st.at >= st.duration() {
		st.at, st.cycle = 0, 0
	}
	st.bind = 0
	st.changed()
}

// weights are the face of one character: the performance with the chosen
// expression over it.
func (st *stage) weights(c *character.Cast, pose *character.Audition) map[string]float32 {
	out := poseWeights(c.Assembly, pose)
	kind, name, _ := strings.Cut(st.face, ":")
	switch kind {
	case "face":
		for morph, v := range c.Preset.Faces[int(name[0]-'0')] {
			out[morph] = max(out[morph], float32(v))
		}
	case "morph":
		if _, ok := out[name]; ok {
			out[name] = max(out[name], 1)
		}
	}
	return out
}

func (st *stage) colors(c *character.Cast) map[string]uint32 {
	return c.Preset.LookColors(st.looks[c.Path])
}

func (st *stage) wear(name, group, look string) {
	if st.looks[name] == nil {
		st.looks[name] = map[string]string{}
	}
	st.looks[name][group] = look
	delete(st.thumbs, name)
	st.changed()
}

// reset makes room for the preset that was just opened. The light, the scenery
// and the other choices about the stage itself stay.
func (st *stage) reset(e *studio) {
	st.closeVoice()
	name := filepath.ToSlash(e.char.ed.Path())
	version := slices.ContainsFunc(st.versions(e.char.ed.Preset().ID), func(en character.Entry) bool { return en.Path == st.compare })
	if st.compare == name || st.pair == pairVersions && !version {
		st.pair = pairOff
	}
	// It can be edited from now on, so read it again once another one is open.
	if c := st.casts[name]; c != nil {
		delete(st.meshes, c.Assembly)
		delete(st.casts, name)
	}
	st.asm, st.set, st.page, st.framed = nil, 0, 0, false
	st.clip, st.face = -1, ""
}

// openCast puts another preset of the project on the stage.
func (e *studio) openCast(name string) {
	c := &e.char
	st := c.stage
	if name == filepath.ToSlash(c.ed.Path()) {
		return
	}
	if c.ed.Dirty() {
		e.fail(fmt.Errorf("save or undo the changes to %s before opening another character", c.ed.Path()))
		return
	}
	ed, err := character.Open(e.view.w.App(), e.root, filepath.FromSlash(name), document.Recovery{Replay: e.recover})
	if errors.Is(err, document.ErrRecovery) {
		err = fmt.Errorf("%w: restart with -recover to replay edits", err)
	}
	if err != nil {
		e.fail(err)
		return
	}
	if err := c.ed.Close(); err != nil {
		e.fail(err)
	}
	*c = characterView{ed: ed, pick: map[string]int{}, on: true, stage: st}
	e.charPath = ed.Path()
	st.reset(e)
	st.sync(e)
	e.status = "Character    /    " + ed.Path()
	e.remember()
}

// versions are the presets that share an ID, by version.
func (st *stage) versions(id string) []character.Entry {
	var out []character.Entry
	for _, en := range st.roster {
		if en.ID == id && en.Problem == nil {
			out = append(out, en)
		}
	}
	slices.SortStableFunc(out, func(a, b character.Entry) int { return a.Version - b.Version })
	return out
}

// cards are the characters of a group, one for all versions of an ID.
func (st *stage) cards(group string) []character.Entry {
	var out []character.Entry
	for _, en := range st.roster {
		if en.Group == group && !slices.ContainsFunc(out, func(o character.Entry) bool { return o.ID == en.ID }) {
			out = append(out, en)
		}
	}
	return out
}

func (st *stage) setPair(e *studio, mode pairMode, other string) {
	if st.pair == mode && (other == "" || other == st.compare) {
		mode = pairOff
	}
	st.pair = mode
	if mode != pairOff {
		st.compare = other
	}
	st.perform(e, true)
	st.frame(e, st.framing, false)
}

func (e *studio) stageKey(key platform.Key, ctrl bool) error {
	c := &e.char
	st := c.stage
	st.changed()
	if ctrl {
		var err error
		switch key {
		case platform.KeyS:
			e.save()
		case platform.KeyZ:
			err, e.status = c.ed.Undo(), "Undo    /    "+c.ed.Path()
		case platform.KeyY:
			err, e.status = c.ed.Redo(), "Redo    /    "+c.ed.Path()
		case platform.KeyP:
			st.photograph(e)
		case platform.KeyG:
			e.exportCharacter()
		}
		st.sync(e)
		return err
	}
	switch key {
	case platform.KeyEscape:
		switch {
		case st.help || st.menu:
			st.help, st.menu = false, false
		case st.focus:
			st.focus = false
		}
	case platform.KeySpace, keyPlay:
		st.toggle()
	case platform.KeyUp, platform.KeyLeftBracket:
		st.step(e, -1)
	case platform.KeyDown, platform.KeyRightBracket:
		st.step(e, 1)
	case platform.KeyLeft, platform.KeyRight:
		if st.pose == nil {
			break
		}
		d := st.pose.FrameTime()
		if key == platform.KeyLeft {
			d = -d
		}
		st.playing = false
		st.seek(st.at + d)
		st.follow(e, true)
	case platform.KeyHome:
		st.cycle = 0
		st.seek(0)
		st.follow(e, true)
	case platform.KeyB:
		st.frame(e, "Body", false)
	case platform.KeyF:
		st.frame(e, "Face", false)
	case platform.KeyL:
		st.frame(e, "Legs", false)
	case platform.Key1, platform.Key2, platform.Key3, platform.Key4, platform.Key5:
		st.turn(stageAngles[key-platform.Key1].yaw)
	case platform.KeyR:
		st.spin = !st.spin
	case platform.KeyMinus:
		st.zoom(1)
	case platform.KeyEqual:
		st.zoom(-1)
	case platform.Key0:
		st.frame(e, "Body", false)
		st.turn(0)
	case platform.KeyM:
		st.mute = !st.mute
	case platform.KeyP:
		st.hidePanel = !st.hidePanel
	case platform.KeyV:
		st.focus = !st.focus
	case platform.KeySlash:
		st.help = !st.help
	case platform.KeyE:
		e.buildCharacter()
	}
	return nil
}

func (e *studio) buildCharacter() {
	st := e.char.stage
	st.closeVoice()
	st.build = true
	e.char.problem = ""
	e.status = "Build    /    " + e.char.ed.Path() + "    /    Esc returns to the stage"
}

func (e *studio) closeBuild() {
	c := &e.char
	c.stage.build, c.showCamera, c.showLight = false, false, false
	c.stage.changed()
	c.stage.sync(e)
	e.status = "Character    /    " + c.ed.Path()
}

// freshPath is a name in a folder of the project that no file has.
func freshPath(root, dir, stem, ext string) (string, error) {
	if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
		return "", err
	}
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, stem)
	for i := 1; i < 10000; i++ {
		name := filepath.Join(dir, clean+ext)
		if i > 1 {
			name = filepath.Join(dir, fmt.Sprintf("%s-%d%s", clean, i, ext))
		}
		if _, err := os.Lstat(filepath.Join(root, name)); errors.Is(err, os.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("%s has too many files called %s", dir, clean)
}

// createNew creates a file. It never replaces one.
func createNew(root, name string, write func(*os.File) error) (err error) {
	f, err := os.OpenFile(filepath.Join(root, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	return write(f)
}

// photograph saves the viewport at a high resolution, without the controls.
func (st *stage) photograph(e *studio) {
	if st.capture != nil && st.shot || !e.figures.active {
		return
	}
	view := e.viewRect(e.size)
	h := 2160
	w := h * view.Dx() / max(1, view.Dy())
	if w > 3840 {
		w, h = 3840, 3840*view.Dy()/view.Dx()
	}
	stem := e.char.ed.Preset().ID + "-" + st.title()
	st.shot = true
	st.capture = &figureCapture{size: image.Pt(w, h), done: func(img *image.RGBA, err error) {
		st.capture, st.shot = nil, false
		if err != nil {
			e.fail(err)
			return
		}
		// Compressing takes a moment, so it does not hold up the picture.
		app := e.view.w.App()
		go func() {
			opaque(img)
			name, err := freshPath(e.root, "captures", stem, ".png")
			if err == nil {
				err = createNew(e.root, name, func(f *os.File) error { return png.Encode(f, img) })
			}
			_ = app.Post(func() {
				e.status = "Saved picture    /    " + name
				if err != nil {
					e.fail(err)
				}
				e.painted = image.Point{}
			})
		}()
	}}
	e.status = "Saving picture"
	st.changed()
}

func opaque(img *image.RGBA) {
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
}

// exportCharacter writes the character with its motions, lines and chosen
// looks as one GLB.
func (e *studio) exportCharacter() {
	st := e.char.stage
	cast := e.char.ed.Cast()
	if cast.Assembly == nil {
		e.fail(errors.New("the character does not assemble"))
		return
	}
	name, err := freshPath(e.root, "exports", cast.Preset.ID, ".glb")
	var report character.ExportReport
	if err == nil {
		err = createNew(e.root, name, func(f *os.File) (err error) {
			report, err = cast.Export(f, character.ExportOptions{Colors: st.colors(cast)})
			return err
		})
	}
	if err != nil {
		e.fail(err)
		return
	}
	e.status = fmt.Sprintf("Exported    /    %s    /    %d animations", name, report.Animations)
	if len(report.Skipped) > 0 {
		e.status += fmt.Sprintf("    /    %d left out: %s", len(report.Skipped), report.Skipped[0])
	}
}

// expressions are what the face can be set to: stored faces, then single
// controls that are neither speech nor blinks.
func (st *stage) expressions(p *character.Preset, asm *character.Assembly) [][2]string {
	out := [][2]string{{"", "Neutral"}}
	for _, i := range slices.Sorted(maps.Keys(p.Faces)) {
		out = append(out, [2]string{fmt.Sprintf("face:%d", i), fmt.Sprintf("Face %d", i)})
	}
	for _, m := range asm.FaceMorphs() {
		low := strings.ToLower(m)
		if strings.HasPrefix(low, "viseme") || strings.HasPrefix(low, "blink") {
			continue
		}
		out = append(out, [2]string{"morph:" + m, humanize(m)})
	}
	return out
}

func durationPart(d time.Duration, k float64) time.Duration {
	return time.Duration(float64(d) * max(0, min(1, k)))
}

func rad(deg float64) float64 { return deg * math.Pi / 180 }

func (e *studio) closeStage() error {
	if st := e.char.stage; st != nil {
		st.closeVoice()
	}
	return nil
}
