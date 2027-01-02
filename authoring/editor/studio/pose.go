package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The pose editor samples an isolated audition without starting the audio
// device or advancing time. Play gets a different copy and leaves this
// cursor in place when stopped.
type poseEditor struct {
	sample         *character.Audition
	tracks         []timelineTrack
	track          int
	morphs, mouths []string
	expression     *characters.Clip
	weights        []characters.Weight
	bar            image.Rectangle
	scrubbing      bool
}

func (c *characterView) displayedPose() *character.Audition {
	if c.aud == nil && c.pose != nil {
		return c.pose.sample
	}
	return c.aud
}

func (e *studio) editPose(face bool) error {
	c := &e.char
	lines := c.ed.Preset().Lines
	if len(lines) == 0 {
		return fmt.Errorf("add a dialogue line before editing poses")
	}
	c.line = min(c.line, len(lines)-1)
	start := timelineTrack{kind: bodyTrack, name: c.ed.Preset().ProjectJoint("head")}
	if face {
		start = timelineTrack{kind: speechTrackKind, name: "Speech"}
	}
	if err := e.loadPose(lines[c.line].ID, start, 0); err != nil {
		return err
	}
	e.status = c.pose.title() + "    /    Select a track and step to a frame"
	return nil
}

func (e *studio) loadPose(line string, wanted timelineTrack, at time.Duration) error {
	c := &e.char
	mute := c.pose != nil && c.pose.sample.MuteBody
	c.pose = nil
	asm := c.ed.Assembly()
	body := wanted.kind == bodyTrack || wanted.motionChannel()
	if asm == nil || body && len(asm.Joints) == 0 {
		return fmt.Errorf("the character needs a skeleton")
	}
	lines := c.ed.Preset().Lines
	c.line = max(0, min(c.line, len(lines)-1))
	if len(lines) == 0 || lines[c.line].ID != line {
		return nil
	}
	a, err := c.ed.Audition(line)
	if err != nil {
		return err
	}
	a.MuteBody = mute && body
	a.Seek(at)
	v := &poseEditor{sample: a}
	if body {
		for _, name := range asm.Joints {
			times := keyTimes(a.Line().JointKeys(name), func(k character.JointKey) time.Duration { return k.At })
			v.tracks = append(v.tracks, timelineTrack{bodyTrack, name, times})
		}
		v.clipTracks()
	} else if err := v.faceTracks(asm); err != nil {
		return err
	}
	v.track = slices.IndexFunc(v.tracks, func(t timelineTrack) bool { return t.kind == wanted.kind && t.name == wanted.name })
	// Undo may have removed the channel. Keep its joint selected.
	if v.track < 0 {
		v.track = max(0, slices.IndexFunc(v.tracks, func(t timelineTrack) bool { return t.kind == bodyTrack && t.name == wanted.name }))
	}
	c.pose = v
	return nil
}

func (v *poseEditor) title() string {
	if v.expression != nil {
		return "Face keys"
	}
	if tr := v.tracks[v.track]; tr.motionChannel() {
		return humanize(string(tr.kind)) + " keys"
	}
	return "Body keys"
}
func (v *poseEditor) name() string          { return v.tracks[v.track].name }
func (v *poseEditor) keys() []time.Duration { return v.tracks[v.track].times }
func (v *poseEditor) selected() (int, bool) {
	keys, at := v.keys(), v.sample.Cursor()
	i := sort.Search(len(keys), func(i int) bool { return keys[i] >= at })
	return i, i < len(keys) && keys[i] == at
}

func (v *poseEditor) rotation() character.JointKey {
	for i, tr := range v.sample.Line().Body {
		if tr.Joint == v.name() {
			return v.sample.Body[i]
		}
	}
	return character.JointKey{At: v.sample.Cursor()}
}

// Round from an absolute frame, never by repeatedly adding a truncated
// frame duration. Split off whole seconds before multiplying by fps.
func nearestFrame(at time.Duration, fps int) int64 {
	return int64(at/time.Second)*int64(fps) + (int64(at%time.Second)*int64(fps)+5e8)/1e9
}

func frameTime(line character.Line, n int64) time.Duration {
	if n <= 0 {
		return 0
	}
	rate := int64(line.FPS)
	sec, ns := n/rate, (n%rate*1e9+rate/2)/rate
	if sec > (math.MaxInt64-ns)/1e9 {
		return line.Length
	}
	return min(line.Length, time.Duration(sec*1e9+ns))
}

func (v *poseEditor) stepTime(dir int) time.Duration {
	line, at := v.sample.Line(), v.sample.Cursor()
	n := nearestFrame(at, line.FPS)
	if t := frameTime(line, n); dir < 0 && t < at || dir > 0 && t > at {
		if !v.tracks[v.track].motionChannel() || clipTickAt(at, line.Length) != clipTickAt(t, line.Length) {
			return t
		}
	}
	return frameTime(line, n+int64(dir))
}

// Snap the pointer to a visible key marker, otherwise to the nearest frame.
func (v *poseEditor) scrub(x int) {
	l := v.sample.Line()
	if x <= v.bar.Min.X {
		v.sample.Seek(0)
		return
	}
	if x >= v.bar.Max.X {
		v.sample.Seek(l.Length)
		return
	}
	f := float64(x-v.bar.Min.X) / float64(v.bar.Dx())
	at := time.Duration(f * float64(l.Length))
	t := frameTime(l, nearestFrame(at, l.FPS))
	keys := v.keys()
	i := sort.Search(len(keys), func(i int) bool { return keys[i] >= at })
	best := 4.0
	for _, k := range keys[max(0, i-1):min(i+1, len(keys))] {
		d := math.Abs(float64(k-at)/float64(l.Length)) * float64(v.bar.Dx())
		if k <= l.Length && d < best {
			t, best = k, d
		}
	}
	v.sample.Seek(t)
}

func (e *studio) poseKey(k platform.Key, ctrl bool) error {
	c := &e.char
	v := c.pose
	a := v.sample
	switch {
	case ctrl && (k == platform.KeyZ || k == platform.KeyY):
		change := c.ed.Undo
		if k == platform.KeyY {
			change = c.ed.Redo
		}
		if err := change(); err != nil {
			return err
		}
		e.status = "Updated    /    " + c.ed.Path()
		return e.loadPose(a.Line().ID, v.tracks[v.track], a.Cursor())
	case ctrl && k == platform.KeyS:
		e.save()
	case ctrl:
	case k == platform.KeyEscape || k == platform.KeyK && v.expression == nil || k == platform.KeyF && v.expression != nil:
		c.pose = nil
		e.status = "Character"
	case v.expression == nil && a.Line().Clip != nil && k == platform.KeyB:
		a.MuteBody = !a.MuteBody
		return e.loadPose(a.Line().ID, v.tracks[v.track], a.Cursor())
	case v.expression == nil && a.Line().Clip != nil && k == platform.KeyR:
		return e.selectMotion(rotationTrack)
	case v.expression == nil && a.Line().Clip != nil && k == platform.KeyT:
		return e.selectMotion(translationTrack)
	case v.expression == nil && a.Line().Clip != nil && k == platform.KeyS:
		return e.selectMotion(scaleTrack)
	case k == platform.KeyV && v.tracks[v.track].motionChannel():
		e.reviewClip()
		return nil
	case k == platform.KeyI && v.tracks[len(v.tracks)-1].motionChannel():
		// Jump over the additive tracks, even on a skeleton that fills
		// several screens. Repeated presses cycle imported channels.
		for i := 1; i <= len(v.tracks); i++ {
			if n := (v.track + i) % len(v.tracks); v.tracks[n].motionChannel() {
				v.track = n
				break
			}
		}
	case k == platform.KeyUp:
		v.track = (v.track + len(v.tracks) - 1) % len(v.tracks)
	case k == platform.KeyDown:
		v.track = (v.track + 1) % len(v.tracks)
	case k == platform.KeyLeft:
		a.Seek(v.stepTime(-1))
	case k == platform.KeyRight:
		a.Seek(v.stepTime(1))
	case k == platform.KeyHome:
		a.Seek(0)
	case k == platform.KeyEnd:
		a.Seek(a.Line().Length)
	case k == platform.KeyPageUp || k == platform.KeyPageDown:
		i, on := v.selected()
		if k == platform.KeyPageUp {
			i--
		} else if on {
			i++
		}
		if keys := v.keys(); i >= 0 && i < len(keys) && keys[i] <= a.Line().Length {
			a.Seek(keys[i])
		}
	case k == platform.KeyEnter:
		if _, ok := v.selected(); !ok {
			return e.changePose("add", 0)
		}
	case k == platform.KeyDelete:
		if _, ok := v.selected(); ok {
			return e.changePose("delete", 0)
		}
	}
	return nil
}

func (e *studio) changePose(action string, dir int) error { return e.changePoseTo(action, dir, nil) }

// changePoseTo takes a step, or puts the number of the action at a typed value,
// in the unit that its row shows.
func (e *studio) changePoseTo(action string, dir int, to *float64) error {
	c := &e.char
	v := c.pose
	if v == nil || e.play != nil {
		return nil
	}
	if v.expression != nil {
		return e.changeFace(action, dir, to)
	}
	if v.tracks[v.track].motionChannel() {
		return e.changeClipPose(action, dir, to)
	}
	line, joint := v.sample.Line().ID, v.name()
	k := v.rotation()
	at := k.At
	var err error
	switch action {
	case "delete":
		err = c.ed.DeleteJointKey(line, joint, at)
	case "move":
		at = v.stepTime(dir)
		if at == k.At {
			return nil
		}
		err = c.ed.MoveJointKey(line, joint, k.At, at)
	default:
		turn := func(angle *float64) {
			*angle += float64(dir) * math.Pi / 36
			if to != nil {
				*angle = *to * math.Pi / 180
			}
		}
		switch action {
		case "yaw":
			turn(&k.Yaw)
		case "pitch":
			turn(&k.Pitch)
		case "roll":
			turn(&k.Roll)
		case "add":
		default:
			return fmt.Errorf("unknown key operation")
		}
		err = c.ed.SetJointKey(line, joint, k)
	}
	if err != nil {
		return err
	}
	e.status = fmt.Sprintf("Edited %s at %s    /    Ctrl+Z to undo", joint, clock(at))
	return e.loadPose(line, v.tracks[v.track], at)
}

func (e *studio) paintPose(p painter, left, mid, right image.Rectangle) {
	v := e.char.pose
	line, at := v.sample.Line(), v.sample.Cursor()
	keys := v.keys()
	index, on := v.selected()
	e.paintFigure(p, e.viewRect(p.size))

	// Keep the selected joint and time visible even on a short panel.
	section := "Joints"
	hasMotion := v.tracks[len(v.tracks)-1].motionChannel()
	if v.expression != nil {
		section = "Face tracks"
	} else if hasMotion {
		section = "Body tracks"
	}
	y := p.panel(left, section, fmt.Sprint(len(v.tracks))) + 6
	room := left.Max.Y - y - pad
	if v.expression != nil || hasMotion {
		room -= 40
	}
	if hasMotion {
		room -= 5 * (ctlH + 5)
		end := left.Max.Y - pad
		x, z := left.Min.X+pad, left.Max.X-pad
		top := end - 5*ctlH - 20
		label := "Body layer on"
		if v.sample.MuteBody {
			label = "Body layer off"
		}
		p.button(image.Rect(x, top, z, top+ctlH), action{label: label, key: "B", primary: !v.sample.MuteBody}, press(platform.KeyB, false))
		for _, item := range []struct {
			kind trackKind
			key  platform.Key
			hint string
		}{{translationTrack, platform.KeyT, "T"}, {rotationTrack, platform.KeyR, "R"}, {scaleTrack, platform.KeyS, "S"}} {
			top += ctlH + 5
			verb := "Edit "
			if line.ClipKeys(v.name(), string(item.kind)) == nil {
				verb = "Add "
			}
			p.button(image.Rect(x, top, z, top+ctlH), action{label: verb + string(item.kind), key: item.hint}, press(item.key, false))
		}

		p.button(image.Rect(left.Min.X+pad, end-ctlH, left.Max.X-pad, end), action{label: "Next motion track", key: "I"}, press(platform.KeyI, false))
	}
	pitch := min(rowH, max(24, room/len(v.tracks)))
	count := max(1, room/pitch)
	first := v.track / count * count
	for i := first; i < min(first+count, len(v.tracks)); i++ {
		tr := v.tracks[i]
		name := humanize(tr.name)
		n := len(tr.times)
		note := fmt.Sprintf("%d keys", n)
		if n == 1 {
			note = "1 key"
		}
		icon := "hierarchy"
		if tr.motionChannel() {
			if i == first || !v.tracks[i-1].motionChannel() {
				y = p.section(left, y+4, "Imported motion", line.Clip.Name)
			}
			name += " · " + humanize(string(tr.kind))
			note = fmt.Sprint(n)
			icon = "panel"
		} else if tr.kind == expressionTrack {
			if i == first || v.tracks[i-1].kind != expressionTrack {
				y = p.section(left, y+4, "Expressions", "")
			}
			icon = "panel"
		} else if tr.kind == speechTrackKind {
			icon = "speech"
		}
		p.row(image.Rect(left.Min.X+6, y, left.Max.X-7, y+pitch-2), entryRow{label: name, icon: icon, note: note, selected: v.track == i}, button{field: "pose/" + string(tr.kind) + "/" + tr.name, do: func() { v.track = i }})
		y += pitch
	}
	p.scroll(left.Max.X-5, left.Min.Y+headH+6, y, first, count, len(v.tracks))

	x, z := mid.Min.X+pad, mid.Max.X-pad
	y = p.panel(mid, v.title(), line.ID) + 10
	y = p.pair(x, z, y, "Time", clock(at)+" / "+clock(line.Length), theme.Bright)
	bar := image.Rect(x+4, y+14, z-4, y+19)
	v.bar = bar
	p.box(bar, 2, theme.Bevel, theme.Bevel)
	pos := func(t time.Duration) int {
		return bar.Min.X + int(math.Round(float64(t)/float64(line.Length)*float64(bar.Dx())))
	}
	for _, k := range keys {
		if k > line.Length {
			break
		}
		u := pos(k)
		p.box(image.Rect(u-3, y+13, u+4, y+20), 3, theme.Jade, theme.Jade)
	}
	u := pos(at)
	p.box(image.Rect(u-1, y+7, u+2, y+26), 1, theme.Orange, theme.Orange)
	y += 36
	row := func(field, label, value string, typed ...number) {
		split := x + 67
		p.text(image.Rect(x, y, split-4, y+ctlH), label, theme.Small, theme.Soft, false)
		var pair [2]button
		for i, dir := range []int{-1, 1} {
			pair[i] = button{step: dir, field: "pose/" + field, do: func() {
				if field == "frame" {
					v.sample.Seek(v.stepTime(dir))
					return
				}
				if err := e.changePose(field, dir); err != nil {
					e.fail(err)
				}
			}}
		}
		if at := image.Rect(split, y, z, y+ctlH); len(typed) > 0 {
			n := typed[0]
			if n.set == nil {
				n.set = func(v float64) error { return e.changePoseTo(field, 0, &v) }
			}
			p.stepNumber(at, "", value, 0, &pair, n)
		} else {
			p.stepper(at, "", value, 0, &pair)
		}
		y += ctlH + 4
	}
	row("frame", "Frame", fmt.Sprintf("%d   ·   %d fps", nearestFrame(at, line.FPS), line.FPS), number{
		// Between two frames, typing the nearest one still goes there.
		now: at.Seconds() * float64(line.FPS), hi: float64(nearestFrame(line.Length, line.FPS)), whole: true,
		set: func(x float64) error { v.sample.Seek(frameTime(line, int64(x))); return nil }})
	state := "Between keys"
	if len(keys) == 0 {
		state = "No keys"
	} else if on {
		state = "On key"
	}
	heading := "Rotation"
	if hasMotion {
		heading = "Body rotation"
	}
	if v.expression != nil || v.tracks[v.track].motionChannel() {
		heading = humanize(string(v.tracks[v.track].kind))
	}
	if v.tracks[v.track].motionChannel() {
		if v.tracks[v.track].kind == rotationTrack {
			heading = "Clip rotation"
		}
		state = v.clipInterpolation() + " · " + state
	}
	y = p.section(mid, y+9, heading, state)
	help := "Each step turns the joint by 5°. Adjusting a pose adds a key at the current time."
	if v.expression != nil {
		help = v.faceRows(row)
	} else if v.tracks[v.track].motionChannel() {
		help = v.clipRows(row)
	} else {
		k := v.rotation()
		degrees := func(field, label string, f float64) {
			f *= 180 / math.Pi
			row(field, label, fmt.Sprintf("%+.1f°", f), number{unit: "°", now: f, lo: -endless, hi: endless})
		}
		degrees("yaw", "Yaw", k.Yaw)
		degrees("pitch", "Pitch", k.Pitch)
		degrees("roll", "Roll", k.Roll)
	}
	y += 5
	m := (x + z) / 2
	p.button(image.Rect(x, y, m-2, y+ctlH), action{label: "Add key", off: on}, press(platform.KeyEnter, false))
	p.button(image.Rect(m+2, y, z, y+ctlH), action{label: "Delete", key: "Del", off: !on || v.lastClipKey()}, press(platform.KeyDelete, false))
	y += ctlH + 10
	p.paragraph(x, z, y, help, theme.Quiet, 4)
	end := mid.Max.Y - pad
	p.button(image.Rect(x, end-2*ctlH-5, z, end-ctlH-5), action{label: "Audition line", key: functionKey(e.options().PlayKey), icon: "play"}, press(keyPlay, false))
	p.button(image.Rect(x, end-ctlH, z, end), action{label: "Done", key: "Esc", primary: true}, press(platform.KeyEscape, false))

	x, z = right.Min.X+pad, right.Max.X-pad
	y = p.panel(right, "Keyframes", humanize(v.name())) + 6
	end = right.Max.Y - pad
	count = max(1, (end-y-2*ctlH-64)/rowH)
	first = max(0, min(index-count/2, len(keys)-count))
	for i := first; i < min(first+count, len(keys)); i++ {
		t := keys[i]
		p.row(image.Rect(right.Min.X+6, y, right.Max.X-7, y+rowH-2), entryRow{label: clock(t), note: v.keyNote(i), selected: on && i == index}, button{field: fmt.Sprintf("pose/key/%d", t), disabled: t > line.Length, do: func() { v.sample.Seek(t) }})
		y += rowH
	}
	p.scroll(right.Max.X-5, right.Min.Y+headH+6, y, first, count, len(keys))
	if len(keys) == 0 {
		p.paragraph(x, z, y+10, "Add a key at the current time to start this track.", theme.Soft, 3)
	}
	y = end - 2*ctlH - 5
	if v.tracks[v.track].motionChannel() {
		p.button(image.Rect(x, y-ctlH-5, z, y-5), action{label: "Review motion", key: "V"}, press(platform.KeyV, false))
	}
	m = (x + z) / 2
	p.button(image.Rect(x, y, m-2, y+ctlH), action{label: "Previous key", off: index == 0}, press(platform.KeyPageUp, false))
	next := index
	if on {
		next++
	}
	p.button(image.Rect(m+2, y, z, y+ctlH), action{label: "Next key", off: next >= len(keys) || keys[next] > line.Length}, press(platform.KeyPageDown, false))
	for i, dir := range []int{-1, 1} {
		a, b := x, m-2
		if i == 1 {
			a, b = m+2, z
		}
		p.button(image.Rect(a, end-ctlH, b, end), action{label: []string{"Move earlier", "Move later"}[i], off: !on || at == v.stepTime(dir)}, button{field: "pose/move", step: dir, do: func() {
			if err := e.changePose("move", dir); err != nil {
				e.fail(err)
			}
		}})
	}
}
