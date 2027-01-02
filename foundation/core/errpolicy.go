package core

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
)

// The engine's error policy (blueprint §3) and where each row of it lives.
//
//	Situation                         Dev build                      Release build
//	Programmer error in simulation    panic; PIE pauses with stack   crash bundle, then exit
//	Asset missing or corrupt          placeholder, console error     placeholder, logged once
//	Shader or pipeline failure        keep last good pipeline        error material, logged
//	Agent request invalid             structured error (ErrorCode)   not present
//	Service goroutine panic           recovered; restart or fail-fast per service
//
// Core's share:
//
//   - A programmer error panics and is never recovered by core. A panic in
//     a system poisons the App (every later frame half fails), so nothing
//     continues with a torn world. A command batch that cannot be rolled
//     back panics for the same reason (see [CommandBus]). Writing the crash
//     bundle and pausing PIE belong to the plugins that own them.
//   - Requests from outside (agents, the editor, replays) fail with errors
//     that carry an [ErrorCode]; [CodeOf] reads it.
//   - [Supervise] runs a service goroutine under its declared
//     [ServicePolicy].
//   - Plugins return errors. They never call os.Exit or log.Fatal.
//
// The asset and pipeline rows are implemented by plugins/assets and
// plugins/render.

// ErrorCode is a stable, locale-independent error code that tells an agent
// what to do next (blueprint §10). Errors returned to outside callers carry
// one; read it with [CodeOf].
type ErrorCode string

// The error codes. Each comment says what the caller should do.
const (
	// CodeConflict: a precondition no longer holds. Re-read and rebuild the
	// batch.
	CodeConflict ErrorCode = "conflict"
	// CodeBusy: a lease or a human edit is in the way. Wait and retry.
	CodeBusy ErrorCode = "busy"
	// CodeInvalid: a schema or reference check failed. Replan; do not retry
	// unchanged.
	CodeInvalid ErrorCode = "invalid"
	// CodeDenied: a scope or read-only mode forbids it. Stop and ask the
	// human.
	CodeDenied ErrorCode = "denied"
	// CodeQuota: a limit was hit. Back off or reduce the request.
	CodeQuota ErrorCode = "quota"
	// CodeNotFound: an unknown UUID, GUID or world. Re-query.
	CodeNotFound ErrorCode = "not_found"
	// CodeRestarting: the server is draining. Reconnect with the resume
	// token.
	CodeRestarting ErrorCode = "restarting"
	// CodeInternal: an engine fault. Report it; retry once.
	CodeInternal ErrorCode = "internal"
)

// CodedError is an error with an [ErrorCode]. Its message is meant for
// people; programs branch on the code.
type CodedError struct {
	Code ErrorCode
	Msg  string
	Err  error // the underlying error, if any
}

// Error returns the code and the message.
func (e *CodedError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Msg, e.Err)
	}
	return string(e.Code) + ": " + e.Msg
}

// Unwrap returns the underlying error.
func (e *CodedError) Unwrap() error { return e.Err }

// Codef returns a *CodedError with a formatted message.
func Codef(code ErrorCode, format string, args ...any) error {
	return &CodedError{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf returns the code of the first *[CodedError] in err's tree, nil for
// a nil error, and [CodeInternal] for an error that carries no code.
func CodeOf(err error) ErrorCode {
	if err == nil {
		return ""
	}
	if ce, ok := errors.AsType[*CodedError](err); ok {
		return ce.Code
	}
	return CodeInternal
}

// ServicePolicy is what happens when a service goroutine fails (returns an
// error or panics): each service declares one (blueprint §15.3).
type ServicePolicy uint8

const (
	// FailFast reports the failure through the TaskGroup and stops the
	// service. The App decides what follows (usually an orderly shutdown).
	FailFast ServicePolicy = iota
	// Restart runs the service again, up to a limit, and reports each
	// failure to the restart callback. A failure past the limit is
	// reported like FailFast.
	Restart
)

// ServiceConfig configures [Supervise].
type ServiceConfig struct {
	Name   string // the task name in the group
	Policy ServicePolicy
	// MaxRestarts bounds the restarts of a Restart service; zero means 3.
	MaxRestarts int
	// OnRestart, if not nil, is called on the service goroutine with each
	// failure that leads to a restart, and the attempt number from 1. It
	// must not block for long.
	OnRestart func(attempt int, err error)
}

// Supervise runs fn as a service in g under cfg.Policy. A panic in fn is
// recovered (as a *[PanicError]) and treated like a returned error. A
// service that returns nil, or stops because g's context was cancelled, is
// done and is not restarted. It fails only if g is closed.
//
// A service holds no frame resource while it restarts: per §15.3, a dead
// writer must not leave a full channel blocking commits, so a service whose
// inputs are channels drains or closes them in its own error path.
func Supervise(g *TaskGroup, cfg ServiceConfig, fn func(ctx context.Context) error) error {
	limit := cfg.MaxRestarts
	if limit <= 0 {
		limit = 3
	}
	return g.Go(cfg.Name, func(ctx context.Context) error {
		for attempt := 1; ; attempt++ {
			err := runService(ctx, fn)
			if err == nil || ctx.Err() != nil {
				return err
			}
			if cfg.Policy != Restart || attempt > limit {
				return fmt.Errorf("service %s failed (attempt %d): %w", cfg.Name, attempt, err)
			}
			if cfg.OnRestart != nil {
				cfg.OnRestart(attempt, err)
			}
		}
	})
}

// runService runs fn once and turns a panic into a *PanicError.
func runService(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return fn(ctx)
}
