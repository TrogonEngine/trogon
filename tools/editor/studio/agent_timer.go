//go:build !windows

package studio

import "time"

type scenarioTimer struct{ begin time.Time }

func (t *scenarioTimer) start() { t.begin = time.Now() }

func (t *scenarioTimer) elapsedMS() (float64, error) {
	return float64(time.Since(t.begin)) / float64(time.Millisecond), nil
}
