package agent

// Changes to the project's files, whoever makes them: a person, another
// program or an agent.
const (
	// MethodFilesChanges reads what changed since a cursor, and can wait.
	MethodFilesChanges = "files.changes"
	// MethodFilesHistory reads every recorded change, newest first.
	MethodFilesHistory = "files.history"
	// MethodFilesRead reads an older version of a file.
	MethodFilesRead = "files.read"
	// MethodFilesRestore puts older versions of files back.
	MethodFilesRestore = "files.restore"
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
		{MethodFilesHistory, AccessFiles, false, "Every recorded change to the asset root's files with its time, newest first, for all files or those under a path. Each row has the version that files.read and files.restore take."},
		{MethodFilesRead, AccessFiles, false, "Read a text file as it was at a version, or just before it (before). Needs a host that keeps file contents (-agent-file-history)."},
		{MethodFilesRestore, AccessFiles, true, "Roll the files under a path, or all, back to a version, or to just before it (before): write older contents back, bring back deleted files, delete files added since. Try dry_run first. The restore is recorded too, so it can be undone."},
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
	// Version names the state of all files just after this change. It is
	// empty for a change that a dry run only plans.
	Version string `json:"version,omitempty"`
	// Kept says that files.read and files.restore have the file as this
	// change left it.
	Kept bool `json:"kept,omitempty"`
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

// FilesReadParams are files.read's parameters.
type FilesReadParams struct {
	Path    string `json:"path"`
	Version string `json:"version"`          // of a FileChange, or a next_cursor of files.changes
	Before  bool   `json:"before,omitempty"` // just before the version instead
}

// FilesReadResult is files.read's result.
type FilesReadResult struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Text is the file's start, at most 256 KiB; left out if Binary.
	Text   *Text `json:"text,omitempty"`
	Binary bool  `json:"binary,omitempty"` // not UTF-8 text
	Meta
}

// FilesRestoreParams are files.restore's parameters.
type FilesRestoreParams struct {
	Version string `json:"version"`          // as in FilesReadParams
	Before  bool   `json:"before,omitempty"` // to undo the change itself
	// Under is the file or folder to roll back. All means every file, and
	// goes without Under.
	Under  string `json:"under,omitempty"`
	All    bool   `json:"all,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"` // only say what would change
}

// FilesRestoreResult is files.restore's result. Open documents and loaded
// assets do not follow by themselves: see scene.reload and assets.reload.
type FilesRestoreResult struct {
	Changes []FileChange `json:"changes"` // the first 500 of Total
	Total   int          `json:"total"`
	DryRun  bool         `json:"dry_run,omitempty"`
	// Undo is the version to restore, with the same under or all, to go
	// back to how the files were. Empty if nothing changed.
	Undo string `json:"undo,omitempty"`
	Meta
}
