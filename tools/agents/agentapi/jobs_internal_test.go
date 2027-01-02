//go:build agentapi

package agentapi

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestJobExpiryLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		newJob := func(id string) *job {
			return &job{id: id, done: make(chan struct{}), cancel: func() {}}
		}
		a, b, late := newJob("a"), newJob("b"), newJob("late")
		table := jobTable{jobs: []*job{a, b, late}}
		expiry := func() *time.Timer {
			table.mu.Lock()
			defer table.mu.Unlock()
			return table.expiry
		}
		table.end(a, time.Now, nil, nil)
		timer := expiry()
		time.Sleep(jobKeep / 2)
		table.end(b, time.Now, nil, nil)
		if timer == nil || expiry() != timer {
			t.Fatal("completed jobs should share an expiry timer")
		}
		time.Sleep(jobKeep / 2)
		synctest.Wait()
		if jobs := table.names(); len(jobs) != 2 || jobs[0] != b.id || expiry() == nil {
			t.Fatal("first expiry should retain the next result and schedule its expiry")
		}
		table.close()
		table.end(late, time.Now, nil, nil)
		if expiry() != nil || len(table.names()) != 0 {
			t.Fatal("closed table retained a timer or job")
		}
	})
}
