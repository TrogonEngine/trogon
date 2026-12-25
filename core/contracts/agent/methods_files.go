package agent

// Changes to the project's files, whoever makes them: a person, another
// program or an agent.
const (
	// MethodFilesChanges reads what changed since a cursor, and can wait.
	MethodFilesChanges = "files.changes"
	// MethodFilesHistory reads every recorded change, newest first.
	MethodFilesHistory = "files.history"
)

// The kinds of a [FileChange].
const (
	FileAdded   = "added"
	FileEdited  = "edited"
	FileDeleted = "deleted"
)

// filesMethods are the methods this file adds; [Methods] lists them.
func filesMethods() []MethodInfo {
	return []MethodInfo{
		{MethodFilesChanges, AccessFiles, false, "Files of the asset root added, edited or deleted since a cursor (without one, since the engine started), one row per file; poll on with next_cursor, or let wait_ms wait for the next change."},
		{MethodFilesHistory, AccessFiles, false, "Every recorded change to the asset root's files with its time, newest first, for all files or those under a path. It records that a file changed, not its contents."},
	}
}

// FilesChangesParams are files.changes' parameters.
type FilesChangesParams struct {
	// Cursor is a previous answer's next_cursor. Without it, the changes
	// since the engine started.
	Cursor string `json:"cursor,omitempty"`
	// Under is a file or folder; only changes to it or below it count.
	Under string `json:"under,omitempty"`
	// Limit is the most files returned: at most 500, which 0 means too.
	Limit int `json:"limit,omitempty"`
	// WaitMS is how long to wait for a change when there is none yet, at
	// most 30000. The connection serves nothing else meanwhile.
	WaitMS int `json:"wait_ms,omitempty"`
}

// FileChange is one change to a file. A renamed file is deleted under its
// old path and added under the new one.
type FileChange struct {
	Path   string `json:"path"`   // slash-separated, below the asset root
	Change string `json:"change"` // added, edited or deleted
	// Time is when the engine noticed it, RFC 3339 with nanoseconds.
	Time string `json:"time"`
	Size int64  `json:"size"` // in bytes; 0 for a deleted file
}

// FilesChangesResult is files.changes' result.
type FilesChangesResult struct {
	// Changes has one row per file, in path order: the difference between
	// the cursor and now. A file added and deleted in between is left out.
	Changes    []FileChange `json:"changes"`
	NextCursor string       `json:"next_cursor"`
	// Truncated says that more files changed: call again with next_cursor.
	Truncated bool `json:"truncated,omitempty"`
	// Missed says that changes after the cursor are no longer recorded:
	// look at the files themselves.
	Missed bool `json:"missed,omitempty"`
	Meta
}

// FilesHistoryParams are files.history's parameters.
type FilesHistoryParams struct {
	Under string `json:"under,omitempty"` // as in FilesChangesParams
	// Cursor is a previous answer's next_cursor, for older changes.
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"` // at most 500, which 0 means too
}

// FilesHistoryResult is files.history's result.
type FilesHistoryResult struct {
	Changes []FileChange `json:"changes"` // newest first
	// NextCursor reads on with older changes; empty at the end.
	NextCursor string `json:"next_cursor,omitempty"`
	// Since is when recording started, or the time of the oldest change
	// still kept if older ones were dropped.
	Since string `json:"since"`
	Meta
}
