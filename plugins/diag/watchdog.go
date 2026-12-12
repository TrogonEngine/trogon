package diag

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/trogonengine/trogon/core"
)

// watchState is the watchdog's view of the frame, updated on each check.
// It is a plain value so the rules can be tested with made-up times.
type watchState struct {
	limit, period time.Duration

	last  time.Duration // time of the previous check; 0 before the first
	half  int64         // heartbeat of the half being watched; 0 for none
	start time.Duration // when the watched half counts as started
	fired bool          // the watched half has been reported
}

// check looks at the heartbeat at time now and reports whether the running
// half has just exceeded the limit.
//
// It never fires:
//   - between halves: a host that is not calling frames (paused, occluded,
//     waiting for input, presenting) is not hung;
//   - while the App is suspended;
//   - for time the process itself did not run. If the checks were held up
//     for more than three periods (system sleep, a debugger, SIGSTOP), the
//     half's clock restarts at now (blueprint §15.1).
//
// A half is reported once.
func (w *watchState) check(now time.Duration, half int64, state core.AppState) bool {
	frozen := w.last != 0 && now-w.last > 3*w.period
	w.last = now
	if half == 0 {
		w.half = 0
		return false
	}
	if half != w.half {
		w.half, w.start, w.fired = half, time.Duration(half-1), false
	}
	if frozen || state == core.AppSuspended {
		w.start = now
		return false
	}
	if w.fired || now-w.start <= w.limit {
		return false
	}
	w.fired = true
	return true
}

// stallState is the watchdog's view of the time between frame halves,
// for [Config.StallLimit]. Like watchState it is a plain value, tested
// with made-up times.
type stallState struct {
	limit, period time.Duration

	last  time.Duration // time of the previous check; 0 before the first
	end   int64         // halfEnd of the gap being watched; 0 for none
	start time.Duration // when the gap counts as started
	fired bool          // the gap has been reported
}

// check looks at the heartbeat at time now and reports whether the host
// has just spent longer than the limit outside any frame half.
//
// It never fires while a half runs (that is the hang check's business),
// before the first half, while the App is suspended or occluded (a host
// may stop calling frames then), or for time the process did not run.
// A gap is reported once.
func (w *stallState) check(now time.Duration, running bool, end int64, state core.AppState) bool {
	frozen := w.last != 0 && now-w.last > 3*w.period
	w.last = now
	if running || end == 0 {
		w.end = 0
		return false
	}
	if end != w.end {
		w.end, w.start, w.fired = end, time.Duration(end-1), false
	}
	if frozen || state == core.AppSuspended || state == core.AppOccluded {
		w.start = now
		return false
	}
	if w.fired || now-w.start <= w.limit {
		return false
	}
	w.fired = true
	return true
}

// watchPeriod returns how often the watchdog checks for a given limit.
func watchPeriod(limit time.Duration) time.Duration {
	return min(max(limit/4, 5*time.Millisecond), time.Second)
}

// watchdog checks the heartbeat until ctx is done (blueprint §5.5: a
// heartbeat check with select and a timer). It runs in the plugin's task
// group.
func (p *Plugin) watchdog(ctx context.Context) error {
	w := watchState{limit: p.cfg.HangLimit, period: watchPeriod(p.cfg.HangLimit)}
	if p.cfg.StallLimit > 0 {
		w.period = min(w.period, watchPeriod(p.cfg.StallLimit))
	}
	var seq uint64
	var since int64
	scriptWatch := w
	g := stallState{limit: p.cfg.StallLimit, period: w.period}
	tk := time.NewTicker(w.period)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tk.C:
			now, half, state := p.now(), p.hb.halfStart.Load(), core.AppState(p.hb.state.Load())
			if p.cfg.Scripts != nil {
				id, current := p.cfg.Scripts.Sample()
				if current != seq {
					seq = current
					since = int64(now) + 1
					if seq == 0 {
						since = 0
					}
				}
				if scriptWatch.check(now, since, state) {
					detail := fmt.Sprintf("runaway script %q owner %s", id.Name, id.Owner)
					fmt.Fprintln(p.cfg.Stderr, detail)
					p.reportHang(time.Duration(since-1), w.limit, detail)
					_, still := p.cfg.Scripts.Sample()
					if still == seq && p.cfg.OnRunaway != nil {
						p.cfg.OnRunaway()
					}
				}
			}
			if w.check(now, half, state) && seq == 0 {
				p.reportHang(time.Duration(half-1), w.limit, "")
			}
			if g.limit > 0 {
				end := p.hb.halfEnd.Load()
				if g.check(now, half != 0, end, state) {
					p.reportStall(time.Duration(end-1), g.limit, state)
				}
			}
		}
	}
}

// reportStall writes a stall report: the host has not started a frame
// half since end. Like a hang report it has every goroutine's stack, which
// shows where the host is stuck.
func (p *Plugin) reportStall(end, limit time.Duration, state core.AppState) {
	p.hb.stalls.Add(1)
	at := time.Now()
	frame := p.hb.frame.Load()
	base := reportBase("stall", at, frame)
	tracePath, _ := p.writeFlightTrace(base)

	var b strings.Builder
	elapsed := p.now() - end
	fmt.Fprintf(&b, "god3 stall report\n\nno frame half has started for %v since frame %d (limit %v) while the app is %s: the host is stuck outside the frame\n",
		elapsed.Round(time.Millisecond), frame, limit, state)
	p.writeContext(&b, at, tracePath)
	b.WriteString("\n== all goroutines ==\n")
	b.Write(allStacks())

	path, err := p.saveReport(base+".txt", b.String())
	if err != nil {
		fmt.Fprintf(p.cfg.Stderr, "diag: no frame half for %v after frame %d; report not written: %v\n", elapsed, frame, err)
		return
	}
	fmt.Fprintf(p.cfg.Stderr, "diag: no frame half for %v after frame %d; report: %s\n", elapsed.Round(time.Millisecond), frame, path)
}

// reportHang writes a hang report with every goroutine's stack and the
// flight-recorder trace, and prints where it went.
func (p *Plugin) reportHang(start, limit time.Duration, detail string) {
	p.hb.hangs.Add(1)
	at := time.Now()
	frame := p.hb.frame.Load()
	base := reportBase("hang", at, frame)
	tracePath, _ := p.writeFlightTrace(base)

	var b strings.Builder
	elapsed := p.now() - start
	fmt.Fprintf(&b, "god3 hang report\n\nframe %d has been in %s for %v (limit %v)\n",
		frame, p.stageName(), elapsed.Round(time.Millisecond), limit)
	if detail != "" {
		fmt.Fprintln(&b, detail)
	}
	p.writeContext(&b, at, tracePath)
	b.WriteString("\n== all goroutines ==\n")
	b.Write(allStacks())

	path, err := p.saveReport(base+".txt", b.String())
	if err != nil {
		fmt.Fprintf(p.cfg.Stderr, "diag: frame %d hung in %s for %v; report not written: %v\n", frame, p.stageName(), elapsed, err)
		return
	}
	fmt.Fprintf(p.cfg.Stderr, "diag: frame %d hung in %s for %v; report: %s\n", frame, p.stageName(), elapsed.Round(time.Millisecond), path)
}
