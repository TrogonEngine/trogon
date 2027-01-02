package standalone

import (
	"context"
	"sync"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/studio"
)

// Each generation gets fresh channels. Once settings change, a result
// racing cancellation can only reach the obsolete generation.
type services struct {
	path, project, cache, version string
	installed                     bool
	active                        studio.Settings
	feeds                         studio.Feeds
	stop                          context.CancelFunc
	workers                       sync.WaitGroup
}

func (s *services) configure(next studio.Settings) studio.Feeds {
	if s.stop != nil && next.AutoUpdate == s.active.AutoUpdate && next.CheckMinutes == s.active.CheckMinutes && next.LiveReload == s.active.LiveReload {
		return s.feeds
	}
	if s.stop != nil {
		s.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stop, s.active = cancel, next
	var live chan studio.LiveChange
	if next.LiveReload {
		live = make(chan studio.LiveChange, 2)
		s.workers.Go(func() { watch(ctx, s.project, live, time.Second) })
	}
	var ready chan string
	if s.installed && next.AutoUpdate {
		ready = make(chan string, 1)
		s.workers.Go(func() { updates(ctx, s.cache, s.version, ready, live, time.Duration(next.CheckMinutes)*time.Minute) })
	}
	s.feeds = studio.Feeds{Ready: ready, Live: live}
	return s.feeds
}

func (s *services) save(next studio.Settings) (studio.Feeds, error) {
	if err := next.Write(s.path); err != nil {
		return s.feeds, err
	}
	return s.configure(next), nil
}
