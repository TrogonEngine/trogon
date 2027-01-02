// Package livego replaces individual pure Go gameplay functions in Studio.
// The game keeps its state and decides when a replacement may advance it.
// Outside an opted-in preview the same functions run directly in the game.
package livego

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

// Function is a single gameplay step. Call Step from one simulation thread.
type Function[T any] struct {
	native  func(T) T
	check   func(T) error
	live    *plugin.Live
	wire    codec[T]
	request []byte // owned by the single simulation thread
}

// Bind identifies a top-level Go function in the trusted -preview-functions
// directory. Its file may contain imports, other steps and pure helpers.
// Use a shared package for state. check optionally rejects bad results.
func Bind[T any](id string, fn func(T) T, check func(T) error) (*Function[T], error) {
	if fn == nil || id == "" {
		return nil, errors.New("livego: need a function and ID")
	}
	f := &Function[T]{native: fn, check: check}
	root := os.Getenv("TROGON_LIVE_FUNCTIONS")
	if root == "" {
		return f, nil
	}
	pc := reflect.ValueOf(fn).Pointer()
	sym := runtime.FuncForPC(pc)
	if sym == nil {
		return nil, errors.New("livego: cannot locate function")
	}
	file, _ := sym.FileLine(pc)
	name := sym.Name()
	name = name[strings.LastIndexByte(name, '.')+1:]
	rel, err := filepath.Rel(root, file)
	if err != nil || !filepath.IsLocal(rel) || !filepath.IsAbs(file) {
		return nil, errors.New("livego: function source must be under -preview-functions in an untrimmed build")
	}
	f.wire, err = newCodec[T]()
	if err != nil {
		return nil, err
	}
	generate := func(ctx context.Context) (plugin.LiveSource, error) { return program(ctx, file, name) }
	if _, err := readSource(file, name); err != nil {
		return nil, err
	}
	// Reap a wedged candidate before Studio's one-second preview stop
	// deadline. Leave time for the previous implementation and teardown.
	cfg := plugin.Config{ID: id, Stderr: os.Stderr, Timeout: 350 * time.Millisecond}
	f.live, err = plugin.NewLiveFile(cfg, file, plugin.FirstOperation, generate)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// Binding lets Attach take functions with different state types.
type Binding interface{ worker() *plugin.Live }

func (f *Function[T]) worker() *plugin.Live { return f.live }

// Attach registers the workers with app before startup. Pass the result to
// preview.Run so Studio can show build failures, limits and generations.
func Attach(app *core.App, functions ...Binding) ([]control.Worker, error) {
	var workers []control.Worker
	for _, fn := range functions {
		if w := fn.worker(); w != nil {
			if err := app.AddPlugins(w); err != nil {
				return nil, err
			}
			workers = append(workers, w)
		}
	}
	return workers, nil
}

// Step tries a waiting candidate with the current state. If its first step
// is rejected, run the previous implementation with the same input. Errors
// from the active implementation leave state untouched.
func (f *Function[T]) Step(ctx context.Context, state T) (T, error) {
	if err := ctx.Err(); err != nil {
		return state, err
	}
	var next T
	if f.live != nil {
		status := f.live.Status()
		if status.Ready || status.Generation != 0 {
			request, err := f.wire.encodeInto(f.request, state)
			if err != nil {
				return state, err
			}
			f.request = request
			accept := func(reply []byte) error {
				out, err := f.wire.decode(reply)
				if err == nil && f.check != nil {
					err = f.check(out)
				}
				next = out
				return err
			}
			if status.Ready {
				// Live records the rejection for Studio. Never publish a
				// superseded reply, or execute a successful step twice.
				if applied, _ := f.live.ApplyChecked(ctx, request, accept); applied {
					return next, nil
				}
				if err := ctx.Err(); err != nil {
					return state, err
				}
			}
			if status.Generation != 0 {
				reply, err := f.live.Call(ctx, plugin.FirstOperation, request)
				if err == nil {
					err = accept(reply)
				}
				if err != nil {
					return state, err
				}
				return next, nil
			}
		}
	}
	next = f.native(state)
	if f.check != nil {
		if err := f.check(next); err != nil {
			return state, err
		}
	}
	return next, nil
}
