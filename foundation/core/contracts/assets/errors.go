package assets

import "github.com/trogonengine/trogon/foundation/core"

// Error is the type of this package's sentinel errors. Match them with
// errors.Is; implementations wrap them with context.
type Error string

// Error implements the error interface.
func (e Error) Error() string { return string(e) }

// Sentinel errors.
const (
	// ErrCorrupt reports baked data that fails a check: bad magic, a bad
	// checksum, an offset or count out of range. Decoders return it for any
	// malformed input; they never panic and never allocate more than the
	// input justifies.
	ErrCorrupt Error = "assets: corrupt baked data"
	// ErrVersion reports baked data written by a newer format version than
	// this binary reads. Re-bake, or update the binary.
	ErrVersion Error = "assets: unsupported format version"
	// ErrLimit reports a count or size over the [Limits] table.
	ErrLimit Error = "assets: over a limit"
	// ErrKind reports an asset of another kind than the one asked for.
	ErrKind Error = "assets: wrong asset kind"
	// ErrNotFound reports a GUID no source knows. Its code is
	// [core.CodeNotFound].
	ErrNotFound Error = "assets: not found"
	// ErrClosed reports a call on a registry that has shut down.
	ErrClosed Error = "assets: closed"
	// ErrScope reports an unknown or released scope.
	ErrScope Error = "assets: unknown scope"
	// ErrUnsupported reports a feature an importer or decoder does not
	// support, such as a glTF extension listed as required.
	ErrUnsupported Error = "assets: unsupported"
)

// NotFound returns an error for a GUID no source knows, wrapping
// [ErrNotFound] and carrying [core.CodeNotFound] for agents.
func NotFound(g GUID) error {
	return &core.CodedError{Code: core.CodeNotFound, Msg: "asset " + g.String(), Err: ErrNotFound}
}
