package studio

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// soundLate is the delay of a sound, in milliseconds, that people notice.
const soundLate = 100

// soundCheck runs a scenario of the game and shows which of its events could
// be heard.
type soundCheck struct {
	jobs   *core.TaskGroup
	cancel context.CancelFunc // not nil while one runs
	// listen replaces project.Listen in tests.
	listen func(ctx context.Context, dir, scenario string) (*audioscan.Report, error)
}

// close stops a program that runs.
func (c *soundCheck) close() error {
	if c.jobs == nil {
		return nil
	}
	return c.jobs.Shutdown(3 * time.Second)
}

func (e *studio) canCheckSound() error {
	if err := e.canBuildGame(); err != nil {
		return err
	}
	if e.game.dir == "" {
		return errors.New("choose the game program in Project settings first")
	}
	return nil
}

// openSoundCheck lists the scenarios of the project.
func (e *studio) openSoundCheck() {
	if e.hearing.cancel != nil {
		e.fail(errors.New("a sound check is already running"))
		return
	}
	names, err := project.Scenarios(e.root)
	s := &sheet{name: "sound", title: "Check the sound", note: "Plays a scenario without sound and shows what could be heard", ask: "Find a scenario"}
	if err != nil {
		s.problem = sentence(err)
	}
	s.rows = func(query string) []sheetRow {
		if len(names) == 0 {
			return textRows("There are no scenarios yet. Put .json files in a folder named scenarios, and let the game program run one with -listen and print its report. The platforms example shows how.")
		}
		var rows []sheetRow
		for _, name := range names {
			if matches(query, name) {
				rows = append(rows, sheetRow{id: name, icon: "play", raw: true, label: strings.TrimSuffix(path.Base(name), ".json"), note: path.Dir(name), do: func() { e.checkSound(name) }})
			}
		}
		return rows
	}
	e.showSheet(s)
}

func (e *studio) checkSound(name string) {
	e.closeSheet()
	if !e.mayRun(func() { e.checkSound(name) }) {
		return
	}
	c, app := &e.hearing, e.view.w.App()
	if c.jobs == nil {
		c.jobs = core.NewTaskGroup(app.Context(), "studio.sound", nil)
	}
	listen := c.listen
	if listen == nil {
		log := e.out.log.writer("Game")
		listen = func(ctx context.Context, dir, scenario string) (*audioscan.Report, error) {
			return project.Listen(ctx, dir, scenario, log)
		}
	}
	ctx, cancel := context.WithCancel(c.jobs.Context())
	c.cancel = cancel
	s := &sheet{name: "listening", title: "Checking the sound", note: name, rows: func(string) []sheetRow {
		return []sheetRow{{icon: "refresh", label: "Building the game and playing the scenario", dim: true}}
	}}
	stop := func() { cancel(); e.closeSheet() }
	s.back, s.foot = stop, []popupItem{{action{icon: "stop", label: "Stop", key: "Esc"}, stop}}
	dir, file := e.game.dir, filepath.Join(e.root, filepath.FromSlash(name))
	if err := c.jobs.Go("listen", func(context.Context) error {
		rep, err := listen(ctx, dir, file)
		postUntil(c.jobs.Context(), app, func() {
			c.cancel = nil
			stopped := ctx.Err() != nil
			cancel()
			switch {
			case stopped:
				e.status = "Sound check stopped"
			case rep == nil:
				if e.sheet == s {
					e.closeSheet()
				}
				e.fail(err)
			default:
				if e.sheet == s {
					e.closeSheet()
				}
				e.showSound(name, rep, err)
			}
			e.painted = image.Point{}
		})
		return nil
	}); err != nil {
		cancel()
		c.cancel = nil
		e.fail(err)
		return
	}
	e.showSheet(s)
}

// soundFault says what was wrong with the sound of an event, or nothing.
func soundFault(ev *audioscan.EventSound, rep *audioscan.Report) string {
	switch ev.Verdict {
	case audioscan.Heard:
		if ev.HeardLate != nil && *ev.HeardLate >= soundLate {
			return fmt.Sprintf("%.0f ms late", *ev.HeardLate)
		}
		return ""
	case audioscan.NoSound:
		return "no sound"
	case audioscan.TooQuiet:
		return "too quiet"
	case audioscan.VoiceLimit:
		return "dropped, too many sounds"
	case audioscan.Refused:
		return "refused by the mixer"
	case audioscan.NotInMix:
		return "removed by an effect"
	case audioscan.Masked:
		by := 0
		for _, v := range rep.Sounds {
			if v.Voice == ev.Voice {
				by = v.MaskedBy
			}
		}
		for _, v := range rep.Sounds {
			if v.Voice == by && v.Clip != "" {
				return "covered by " + v.Clip
			}
		}
		return "covered by other sounds"
	}
	return ev.Verdict
}

func (e *studio) showSound(name string, rep *audioscan.Report, failed error) {
	seconds := func(tick uint64) float64 { return float64(tick-min(tick, rep.From)) / float64(rep.TickRate) }
	events := slices.Clone(rep.EventSounds)
	slices.SortStableFunc(events, func(a, b audioscan.EventSound) int { return cmp.Compare(a.Tick, b.Tick) })
	bad := 0
	for i := range events {
		if soundFault(&events[i], rep) != "" {
			bad++
		}
	}
	s := &sheet{name: "heard", title: "What could be heard", back: e.openSoundCheck, chart: 96}
	s.note = fmt.Sprintf("%s    /    %d of %d events need attention", strings.TrimSuffix(path.Base(name), ".json"), bad, len(events))
	if failed != nil {
		s.problem = sentence(failed)
	}
	s.foot = []popupItem{{action{icon: "refresh", label: "Check again", primary: true}, func() { e.checkSound(name) }}, {action{label: "Back", key: "Esc"}, e.openSoundCheck}}
	var rows []sheetRow
	at := map[int]uint64{} // tick of each row, for the mark in the chart
	list := func(title string, faulty bool) {
		first := true
		for i := range events {
			ev := &events[i]
			fault := soundFault(ev, rep)
			if (fault != "") != faulty {
				continue
			}
			if first {
				rows, first = append(rows, sheetRow{heading: true, label: title}), false
			}
			r := sheetRow{id: fmt.Sprint(i), icon: "check", raw: true, label: ev.Name, note: fmt.Sprintf("%.2f s", seconds(ev.Tick)), do: func() {}}
			if faulty {
				r.icon, r.note = "warning", fault+"    /    "+r.note
			} else if ev.By == audioscan.ByTime {
				r.note = "perhaps, matched by time only    /    " + r.note
			}
			at[len(rows)] = ev.Tick
			rows = append(rows, r)
		}
	}
	list("Needs attention", true)
	list("Heard", false)
	rows = append(rows, sheetRow{heading: true, label: "The mix"})
	if rep.Mix.LUFS != nil {
		rows = append(rows, sheetRow{icon: "speech", label: "Loudness", note: fmt.Sprintf("%.1f LUFS", *rep.Mix.LUFS), do: func() {}})
	}
	if n := rep.Mix.Hot.FlatRuns; n > 0 {
		rows = append(rows, sheetRow{icon: "warning", label: "Too loud: it is cut off at the top", note: plural(n, "time"), do: func() {}})
	}
	rows = append(rows, sheetRow{icon: "speech", label: "Silent part", note: fmt.Sprintf("%.0f%%", rep.Mix.SilentShare*100), do: func() {}})
	if rep.Omitted > 0 {
		rows = append(rows, sheetRow{icon: "more-options", label: "The report left some rows out", note: fmt.Sprint(rep.Omitted), dim: true})
	}
	s.rows = func(string) []sheetRow { return rows }
	s.paintChart = func(p painter, r image.Rectangle) {
		p.box(r, 4, theme.Edge, theme.Bevel)
		in := r.Inset(6)
		in.Max.Y -= 14
		span := max(1, float64(rep.To-min(rep.To, rep.From))+1)
		x := func(tick uint64) int {
			return in.Min.X + int(float64(tick-min(tick, rep.From))/span*float64(in.Dx()-1))
		}
		line := rep.Mix.Timeline
		for i, b := range line {
			end := in.Max.X
			if i+1 < len(line) {
				end = x(line[i+1].Tick)
			}
			const floor = -60
			h := int(math.Max(0, math.Min(1, (b.RMS-floor)/-floor)) * float64(in.Dy()-16))
			p.fill(image.Rect(x(b.Tick), in.Max.Y-h, max(x(b.Tick)+1, end-1), in.Max.Y), theme.Steel)
		}
		mark := func(tick uint64, ink uint32, wide int) {
			p.fill(image.Rect(x(tick), in.Min.Y, x(tick)+wide, in.Max.Y), ink)
		}
		for i := range events {
			if soundFault(&events[i], rep) == "" {
				p.fill(image.Rect(x(events[i].Tick), in.Min.Y, x(events[i].Tick)+2, in.Min.Y+10), theme.Jade)
			}
		}
		for i := range events { // over the others
			if soundFault(&events[i], rep) != "" {
				p.fill(image.Rect(x(events[i].Tick), in.Min.Y, x(events[i].Tick)+3, in.Min.Y+16), theme.Danger)
			}
		}
		if tick, ok := at[s.index]; ok {
			mark(tick, theme.Bright, 1)
		}
		foot := image.Rect(in.Min.X, in.Max.Y, in.Max.X, r.Max.Y)
		p.own().text(foot, "0 s", theme.Caption, theme.Quiet, false)
		p.own().put(foot, fmt.Sprintf("%.1f s", seconds(rep.To)), theme.Caption, theme.Quiet, false, alignRight)
	}
	e.showSheet(s)
}
