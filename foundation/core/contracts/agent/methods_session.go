package agent

// Session control and document saving (blueprint §10, M5.8 and M5.10).
const (
	// MethodSessionResume reattaches a session after a lost connection,
	// within the resume grace period, with its leases and workspaces.
	MethodSessionResume = "session.resume"
	// MethodDocSave writes an open edit document to its file.
	MethodDocSave = "doc.save"
)

// ResumeGraceSeconds is how long a session outlives its connection,
// waiting for session.resume (blueprint §10, "Resuming a session";
// proposal).
const ResumeGraceSeconds = 60

// LeaseIdleSeconds is how long an edit-world lease lasts with no call from
// its session (blueprint §10, coarse leases; proposal).
const LeaseIdleSeconds = 600

// sessionMethods are the methods this file adds; [Methods] lists them.
func sessionMethods() []MethodInfo {
	return []MethodInfo{
		MethodInfo{MethodSessionResume, AccessOpen, false, "Reattach a session after a lost connection, within 60 s, with the resume token session.open returned; each token resumes once."},
		MethodInfo{MethodDocSave, AccessWrite, true, "Save an open edit document to its file (needs edit:<doc> and files), if its content hash still matches and the human has no unsaved edits."},
	}
}

// ResumeParams are session.resume's parameters.
type ResumeParams struct {
	AgentID string `json:"agent_id"`
	Token   string `json:"token"`
	// Resume is the resume token of session.open or the last
	// session.resume.
	Resume string `json:"resume"`
}

// DocSaveParams are doc.save's parameters.
type DocSaveParams struct {
	World string `json:"world"` // edit:<doc>
	// Hash is the document's content hash the agent last saw (doc.save's
	// or world.revision's); a different current hash is a conflict.
	Hash string `json:"hash,omitempty"`
}

// DocSaveResult is doc.save's result.
type DocSaveResult struct {
	World string `json:"world"`
	Path  string `json:"path"`  // project-relative
	Hash  string `json:"hash"`  // content hash of the bytes written
	Bytes int    `json:"bytes"` // size written
	Meta
}
