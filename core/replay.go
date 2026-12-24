package core

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

// ReplayFormatVersion is the version of the replay header encoding this
// build writes. A reader refuses a header with a higher version.
const ReplayFormatVersion = 1

// replayMagic starts every replay file.
const replayMagic = "GOD3RPLY"

// Limits on what a replay header may hold, checked before anything is
// allocated.
const (
	maxReplayHeader  = 1 << 20 // bytes of header body
	maxReplayString  = 4096    // bytes per string
	maxReplayPlugins = 4096
)

// Sentinel errors for replay headers.
const (
	// ErrReplayFormat reports bytes that are not a replay header this build
	// can read: a wrong magic, a newer format version, a field past its
	// limit, or a truncated or over-long body.
	ErrReplayFormat Error = "core: malformed replay header"
	// ErrUnverifiable reports a replay recorded under conditions this run
	// does not reproduce (blueprint §3): it can be played, but a state hash
	// mismatch would prove nothing, so it is "unverifiable", not "failed".
	// The concrete error is an *[UnverifiableError].
	ErrUnverifiable Error = "core: replay is unverifiable"
)

// ReplayHeader is the versioned header a replay file starts with (blueprint
// §3). It records what a run's results depend on, so a player can tell
// whether replaying it here can verify its state hashes. After it come the
// per-tick command and input stream and the periodic state hashes; those
// belong to the replay recorder.
//
// Determinism is promised across all builds (editor, headless, game) for
// the same GOARCH and architecture level (decision 0001, option A), so the
// build ID is recorded for diagnosis but not compared.
type ReplayHeader struct {
	// EngineVersion is the engine module's version from the build info,
	// such as "v0.3.0" or "(devel)".
	EngineVersion string
	// BuildID names the exact build: the VCS revision, with "+dirty" when
	// the tree had changes. Empty when the build recorded none.
	BuildID string
	GOOS    string
	GOARCH  string
	// ArchLevel is the micro-architecture level the binary was built for:
	// GOAMD64 on amd64 ("v1" to "v4"), GOARM64 on arm64, and so on. Fused
	// multiply-add and similar choices depend on it.
	ArchLevel string
	// SystemSetHash is [App.SystemSetHash]: which systems ran, in what
	// order.
	SystemSetHash uint64
	// SchemaHash is [SchemaRegistry.Hash]: the persisted component layout.
	SchemaHash uint64
	// PakHash is the content hash of the asset pack the run loaded; zero
	// when it loaded none.
	PakHash [32]byte
	// Plugins lists the plugin IDs in lifecycle order.
	Plugins []string
	// TickRate is the simulation's ticks per second.
	TickRate uint32
	// Seed is the world's random-number seed.
	Seed uint64
	// StartTick is the tick the recording starts after: 0 for a run from
	// a fresh world.
	StartTick uint64
	// StateHashInterval is the number of ticks between the recorded state
	// hashes; 0 when none were recorded (decision 0023).
	StateHashInterval uint32
}

// NewReplayHeader fills a header for recording world w of app now: the
// build from [runtime/debug.ReadBuildInfo], the system-set and schema
// hashes, the plugins, the tick rate, and w's seed and hash interval, with
// StartTick at the current tick. Call it after Start. PakHash is left zero
// for the asset plugin to fill.
func NewReplayHeader(app *App, w *World) ReplayHeader {
	h := ReplayHeader{
		GOOS:              runtime.GOOS,
		GOARCH:            runtime.GOARCH,
		SystemSetHash:     app.SystemSetHash(),
		SchemaHash:        app.Schemas().Hash(),
		Plugins:           app.Order(),
		TickRate:          uint32(app.Clock().TickRate()),
		Seed:              w.Seed(),
		StartTick:         app.Clock().Tick(),
		StateHashInterval: uint32(w.StateHashInterval()),
	}
	h.EngineVersion, h.BuildID, h.ArchLevel = buildIdentity()
	return h
}

// buildIdentity reads the engine version, the VCS revision and the
// architecture level from the running binary's build info.
func buildIdentity() (version, buildID, level string) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", ""
	}
	const module = "github.com/trogonengine/trogon/core"
	if bi.Main.Path == module {
		version = bi.Main.Version
	}
	for _, d := range bi.Deps {
		if d.Path == module {
			version = d.Version
		}
	}
	levelKey := "GO" + strings.ToUpper(runtime.GOARCH) // GOAMD64, GOARM64, GOWASM, ...
	var dirty bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			buildID = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		case levelKey:
			level = s.Value
		}
	}
	if buildID != "" && dirty {
		buildID += "+dirty"
	}
	return version, buildID, level
}

// MarshalBinary encodes the header.
//
// The encoding is the 8 bytes "GOD3RPLY", the format version as a
// little-endian uint16, the length of the body as a little-endian uint32,
// then the body: each field in declaration order, strings as an unsigned
// varint length and the bytes, integers as little-endian fixed width
// (uint64, or uint32 for TickRate and StateHashInterval), PakHash as 32
// bytes, and Plugins as a varint count followed by the strings.
func (h *ReplayHeader) MarshalBinary() ([]byte, error) { return h.AppendBinary(nil) }

// AppendBinary appends the encoding of [ReplayHeader.MarshalBinary] to dst.
// It fails with [ErrReplayFormat] if a field exceeds its limit.
func (h *ReplayHeader) AppendBinary(dst []byte) ([]byte, error) {
	strs := append([]string{h.EngineVersion, h.BuildID, h.GOOS, h.GOARCH, h.ArchLevel}, h.Plugins...)
	for _, s := range strs {
		if len(s) > maxReplayString {
			return dst, fmt.Errorf("%w: a string of %d bytes (limit %d)", ErrReplayFormat, len(s), maxReplayString)
		}
	}
	if len(h.Plugins) > maxReplayPlugins {
		return dst, fmt.Errorf("%w: %d plugins (limit %d)", ErrReplayFormat, len(h.Plugins), maxReplayPlugins)
	}
	var body []byte
	str := func(s string) {
		body = binary.AppendUvarint(body, uint64(len(s)))
		body = append(body, s...)
	}
	u64 := func(v uint64) { body = binary.LittleEndian.AppendUint64(body, v) }
	u32 := func(v uint32) { body = binary.LittleEndian.AppendUint32(body, v) }
	str(h.EngineVersion)
	str(h.BuildID)
	str(h.GOOS)
	str(h.GOARCH)
	str(h.ArchLevel)
	u64(h.SystemSetHash)
	u64(h.SchemaHash)
	body = append(body, h.PakHash[:]...)
	body = binary.AppendUvarint(body, uint64(len(h.Plugins)))
	for _, p := range h.Plugins {
		str(p)
	}
	u32(h.TickRate)
	u64(h.Seed)
	u64(h.StartTick)
	u32(h.StateHashInterval)

	dst = append(dst, replayMagic...)
	dst = binary.LittleEndian.AppendUint16(dst, ReplayFormatVersion)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(body)))
	return append(dst, body...), nil
}

// UnmarshalBinary decodes a header written by [ReplayHeader.MarshalBinary].
// data must hold exactly one header. It fails with [ErrReplayFormat].
func (h *ReplayHeader) UnmarshalBinary(data []byte) error {
	r := bytes.NewReader(data)
	got, err := ReadReplayHeader(r)
	if err != nil {
		return err
	}
	if r.Len() != 0 {
		return fmt.Errorf("%w: %d bytes after the header", ErrReplayFormat, r.Len())
	}
	*h = got
	return nil
}

// ReadReplayHeader reads one header from the start of a replay stream and
// leaves r just after it. It reads no more than the header's declared
// length, which is limited before anything is allocated.
func ReadReplayHeader(r io.Reader) (ReplayHeader, error) {
	var pre [len(replayMagic) + 6]byte
	if _, err := io.ReadFull(r, pre[:]); err != nil {
		return ReplayHeader{}, fmt.Errorf("%w: %w", ErrReplayFormat, err)
	}
	if string(pre[:len(replayMagic)]) != replayMagic {
		return ReplayHeader{}, fmt.Errorf("%w: not a replay file", ErrReplayFormat)
	}
	version := binary.LittleEndian.Uint16(pre[len(replayMagic):])
	if version == 0 || version > ReplayFormatVersion {
		return ReplayHeader{}, fmt.Errorf("%w: format version %d (this build reads up to %d)", ErrReplayFormat, version, ReplayFormatVersion)
	}
	n := binary.LittleEndian.Uint32(pre[len(replayMagic)+2:])
	if n > maxReplayHeader {
		return ReplayHeader{}, fmt.Errorf("%w: header of %d bytes (limit %d)", ErrReplayFormat, n, maxReplayHeader)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return ReplayHeader{}, fmt.Errorf("%w: %w", ErrReplayFormat, err)
	}
	d := replayDecoder{b: body}
	var h ReplayHeader
	h.EngineVersion = d.str()
	h.BuildID = d.str()
	h.GOOS = d.str()
	h.GOARCH = d.str()
	h.ArchLevel = d.str()
	h.SystemSetHash = d.u64()
	h.SchemaHash = d.u64()
	copy(h.PakHash[:], d.take(32))
	if count := d.uvarint(); count > maxReplayPlugins {
		d.fail("plugin count %d", count)
	} else if count > 0 && d.err == nil {
		h.Plugins = make([]string, 0, min(count, uint64(len(d.b))))
		for range count {
			h.Plugins = append(h.Plugins, d.str())
		}
	}
	h.TickRate = d.u32()
	h.Seed = d.u64()
	h.StartTick = d.u64()
	h.StateHashInterval = d.u32()
	if d.err == nil && len(d.b) != 0 {
		d.fail("%d unread bytes in the body", len(d.b))
	}
	if d.err != nil {
		return ReplayHeader{}, d.err
	}
	return h, nil
}

// replayDecoder reads a header body; the first error sticks.
type replayDecoder struct {
	b   []byte
	err error
}

func (d *replayDecoder) fail(format string, args ...any) {
	if d.err == nil {
		d.err = fmt.Errorf("%w: %s", ErrReplayFormat, fmt.Sprintf(format, args...))
	}
	d.b = nil
}

func (d *replayDecoder) take(n int) []byte {
	if d.err != nil || len(d.b) < n {
		d.fail("truncated body")
		return make([]byte, n)
	}
	p := d.b[:n]
	d.b = d.b[n:]
	return p
}

func (d *replayDecoder) uvarint() uint64 {
	if d.err != nil {
		return 0
	}
	v, n := binary.Uvarint(d.b)
	if n <= 0 {
		d.fail("bad varint")
		return 0
	}
	d.b = d.b[n:]
	return v
}

func (d *replayDecoder) str() string {
	n := d.uvarint()
	if n > maxReplayString {
		d.fail("string of %d bytes", n)
		return ""
	}
	return string(d.take(int(n)))
}

func (d *replayDecoder) u64() uint64 { return binary.LittleEndian.Uint64(d.take(8)) }
func (d *replayDecoder) u32() uint32 { return binary.LittleEndian.Uint32(d.take(4)) }

// UnverifiableError lists why a replay cannot be verified here. It matches
// [ErrUnverifiable] under [errors.Is].
type UnverifiableError struct {
	Reasons []string
}

// Error lists the reasons.
func (e *UnverifiableError) Error() string {
	return string(ErrUnverifiable) + ": " + strings.Join(e.Reasons, "; ")
}

// Is reports whether target is [ErrUnverifiable].
func (e *UnverifiableError) Is(target error) bool { return target == ErrUnverifiable }

// Verifiable reports whether a replay recorded with header h can be
// verified by a run with header current. It returns nil if so, and an
// *[UnverifiableError] naming every difference if not. The compared fields
// are those the simulation's results depend on: GOARCH, ArchLevel,
// SystemSetHash, SchemaHash, PakHash and TickRate. The build, the OS and
// the plugin list are informational: the system-set and schema hashes
// already cover what plugins change. Seed and StartTick describe the
// recording, and the player applies them.
func (h *ReplayHeader) Verifiable(current *ReplayHeader) error {
	var why []string
	diff := func(name string, rec, cur any) {
		why = append(why, fmt.Sprintf("%s was %v, is %v", name, rec, cur))
	}
	if h.GOARCH != current.GOARCH {
		diff("GOARCH", h.GOARCH, current.GOARCH)
	}
	if h.ArchLevel != current.ArchLevel {
		diff("architecture level", h.ArchLevel, current.ArchLevel)
	}
	if h.SystemSetHash != current.SystemSetHash {
		diff("system-set hash", fmt.Sprintf("%016x", h.SystemSetHash), fmt.Sprintf("%016x", current.SystemSetHash))
	}
	if h.SchemaHash != current.SchemaHash {
		diff("schema hash", fmt.Sprintf("%016x", h.SchemaHash), fmt.Sprintf("%016x", current.SchemaHash))
	}
	if h.PakHash != current.PakHash {
		diff("pak hash", fmt.Sprintf("%x", h.PakHash), fmt.Sprintf("%x", current.PakHash))
	}
	if h.TickRate != current.TickRate {
		diff("tick rate", h.TickRate, current.TickRate)
	}
	if why == nil {
		return nil
	}
	return &UnverifiableError{Reasons: slices.Clip(why)}
}
