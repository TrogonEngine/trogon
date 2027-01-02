package standalone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/studioupdate"
	"github.com/trogonengine/trogon/authoring/editor/studio"
)

// Watch one optional project file. Reopen it to follow atomic saves and
// keep all disk I/O off the UI thread. A deleted override restores defaults.
func watch(ctx context.Context, project string, changes chan<- studio.LiveChange, interval time.Duration) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return
	}
	defer root.Close()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var last []byte
	var reported bool
	for {
		data, err := readLive(root)
		if err != nil {
			if !reported {
				fmt.Fprintln(os.Stderr, "Studio settings:", err)
			}
			reported = true
		} else if !bytes.Equal(data, last) || (data == nil) != (last == nil) {
			select {
			case changes <- studio.LiveChange{Data: data}:
				last, reported = data, false
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func readLive(root *os.Root) ([]byte, error) {
	const name = "studio.live.json"
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > studioupdate.MaxLiveSize {
		return nil, errors.New("expected a regular studio.live.json of at most 64 KiB")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, studioupdate.MaxLiveSize+1))
	if len(b) > studioupdate.MaxLiveSize {
		return nil, errors.New("Studio settings too large")
	}
	return b, err
}

func updates(ctx context.Context, cache, current string, ready chan<- string, live chan<- studio.LiveChange, interval time.Duration) {
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for {
		tag, err := prepare(ctx, cache, current, true)
		if err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "Studio update deferred:", err)
		} else if tag != "" {
			var data []byte
			if live != nil {
				check, cancel := context.WithTimeout(ctx, time.Minute)
				data, err = studioupdate.LiveDelta(check, cache, current, tag)
				cancel()
				if err != nil {
					fmt.Fprintln(os.Stderr, "Using a full Studio update:", err)
				}
			}
			if data == nil {
				select {
				case ready <- tag:
				case <-ctx.Done():
				}
				return
			}
			select {
			case live <- studio.LiveChange{Version: tag, Data: data}:
				current = tag
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
	}
}
