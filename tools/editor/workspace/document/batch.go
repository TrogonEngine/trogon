package document

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Batch describes one keyed undo step: either a list of new entities given
// by their components (Spawns), or field commands, entities to put in and
// entities to take out, with optional preconditions.
// SessionID attributes the step. A reconnect may change it. An empty
// IdempotencyKey makes a step that no retry can find.
type Batch struct {
	AgentID, IdempotencyKey string
	SessionID               uint32
	Durability              string // "" follows the journal writer, "synced" waits for sync
	Label                   string
	Commands                []core.Command
	Preconditions           []core.Precondition
	Spawns                  [][]world.SceneComponent
	// Put holds whole entities by ID. One the document already holds is
	// rebuilt: it gets exactly these components, and keeps those the
	// editor does not know. Commands apply after Put and Remove and may
	// write to the entities put in. Prefab members can only be written to
	// by Commands. Entities of Remove already gone are ignored.
	Put    []world.SceneEntity
	Remove []uuid.UUID
	// Approved marks a batch the human approved in the editor, such as an
	// accepted Lab proposal: the editor's Ctrl+Z ([UndoOwnChecked]) treats
	// it as the human's own step. Other agent batches it never undoes.
	Approved bool
}

// BatchResult identifies the original edit even after undo or a later save.
// Minted follows request order, independent of the scene's UUID sort order.
type BatchResult struct {
	Revision uint64
	Minted   []uuid.UUID
	Replayed bool
}

type requestKey struct{ Agent, Key string }

type receipt struct {
	requestKey
	Digest   [32]byte
	Expires  int64 // Unix milliseconds
	Revision uint64
	Minted   []uuid.UUID `json:",omitempty"`
	Session  uint32      `json:",omitempty"` // attributes the edit for history.revert_session
	Approved bool        `json:",omitempty"` // see Batch.Approved
}

// Keep the result on disk with the edit, including for saved or undone
// branches. Only live keys and their record offsets need to stay resident.
type requestIndex struct {
	expires int64
	step    step
}

const maxRequests = 4096

func (k requestKey) valid() bool {
	return k.Agent != "" && len(k.Agent) <= 200 && utf8.ValidString(k.Agent) &&
		k.Key != "" && len(k.Key) <= 200 && utf8.ValidString(k.Key)
}

// ApplyBatch scopes keys to the document and agent for 24 hours. Look up
// retries before checking live preconditions or minting IDs. A nonzero
// revision with an I/O error means the edit took effect in memory. Retry
// the same request to flush it without applying the edit twice.
func (d *Document) ApplyBatch(b Batch) (BatchResult, error) {
	key, ttl := requestKey{b.AgentID, b.IdempotencyKey}, 24*time.Hour
	if key.Key == "" {
		// The receipt still attributes the step, but holds no live key.
		key.Key, ttl = uuid.NewV4().String(), 0
	}
	if !key.valid() || len(b.Label) > 200 || !utf8.ValidString(b.Label) || (b.Durability != "" && b.Durability != "synced") {
		return BatchResult{}, core.Codef(core.CodeInvalid, "invalid agent, key, label or durability")
	}
	hash, err := b.digest()
	if err != nil {
		return BatchResult{}, err
	}
	j := &d.journal
	now := time.Now()
	if entry, ok := j.requests[key]; ok && entry.expires > now.UnixMilli() {
		r, err := j.read(entry.step)
		if err != nil {
			return BatchResult{}, err
		}
		if r.Request == nil || r.Request.requestKey != key || r.Request.Digest != hash {
			return BatchResult{}, core.Codef(core.CodeInvalid, "idempotency key reused with a different batch")
		}
		// A retry may upgrade a grouped write or follow a failed sync.
		// Never let a later unrelated write failure invalidate a durable result.
		if synced, _ := j.snapshot(); entry.step.offset >= synced {
			err = j.flush()
		}
		return BatchResult{r.Request.Revision, r.Request.Minted, true}, err
	}
	if err := j.requestSpace(now.UnixMilli()); err != nil {
		return BatchResult{}, err
	}
	req := &receipt{requestKey: key, Digest: hash, Expires: now.Add(ttl).UnixMilli(), Session: b.SessionID, Approved: b.Approved}
	batch := &core.Batch{
		Author: core.Author{Kind: core.AuthorAgent, ID: b.SessionID},
		Label:  b.Label, Commands: b.Commands, Preconditions: b.Preconditions,
	}
	switch {
	case len(b.Spawns) != 0:
		err = d.spawnBatch(b, req)
	case len(b.Put)+len(b.Remove) != 0:
		// The entities are rebuilt before the bus sees the batch, so
		// check their revisions here.
		if err = d.preconditions(b.Preconditions); err != nil {
			return BatchResult{}, err
		}
		batch.Preconditions = nil
		err = d.restructure(b.Put, b.Remove, batch, record{Label: b.Label, Request: req})
	default:
		err = d.edit(batch, req)
	}
	if req.Revision == 0 {
		return BatchResult{}, err
	}
	if err == nil && b.Durability == "synced" {
		err = j.flush()
	}
	return BatchResult{Revision: req.Revision, Minted: req.Minted}, err
}

func (d *Document) preconditions(pre []core.Precondition) error {
	st, _ := world.StoreOf(d.w)
	for i, p := range pre {
		rev, err := st.(core.CommandTarget).EntityRevision(p.Entity)
		if err != nil {
			return err
		}
		if rev != p.Revision {
			return core.Codef(core.CodeConflict, "precondition %d: entity %s is at revision %d, not %d", i, p.Entity, rev, p.Revision)
		}
	}
	return nil
}

func (d *Document) spawnBatch(b Batch, req *receipt) error {
	sc := &world.Scene{}
	for _, components := range b.Spawns {
		id := uuid.NewV7()
		req.Minted = append(req.Minted, id)
		sc.Entities = append(sc.Entities, cloneEntity(world.SceneEntity{ID: id, Components: components}))
	}
	st, _ := world.StoreOf(d.w)
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return err
	}
	_, err = d.insertRecord(record{Label: b.Label, Entities: data, Request: req})
	return err
}

// Fields are self-delimiting on the wire. JSON of core.Value would lose
// the entire value, and in-memory text and array handles are process-local.
// Length-prefix every variable part, including opaque component bytes.
func (b Batch) digest() ([32]byte, error) {
	edits := len(b.Commands) + len(b.Put) + len(b.Remove)
	if (edits == 0) == (len(b.Spawns) == 0) || len(b.Spawns) != 0 && len(b.Preconditions) != 0 {
		return [32]byte{}, core.Codef(core.CodeInvalid, "expected edits with optional preconditions or spawns")
	}
	if max(len(b.Commands), len(b.Put), len(b.Remove), len(b.Spawns), len(b.Preconditions)) > core.MaxBatchCommands {
		return [32]byte{}, core.Codef(core.CodeQuota, "batch too large")
	}
	seen := make(map[uuid.UUID]bool, len(b.Put)+len(b.Remove))
	once := func(id uuid.UUID) error {
		if id == (uuid.UUID{}) || seen[id] {
			return core.Codef(core.CodeInvalid, "entities put in and taken out must have distinct IDs")
		}
		seen[id] = true
		return nil
	}
	for _, e := range b.Put {
		if err := once(e.ID); err != nil {
			return [32]byte{}, err
		}
	}
	for _, id := range b.Remove {
		if err := once(id); err != nil {
			return [32]byte{}, err
		}
	}
	h := sha256.New()
	var buf [binary.MaxVarintLen64]byte
	number := func(n uint64) { h.Write(binary.AppendUvarint(buf[:0], n)) }
	blob := func(p []byte) {
		number(uint64(len(p)))
		h.Write(p)
	}
	var encoded []byte
	field := func(id core.FieldID, v core.Value) error {
		if id == 0 || !v.Kind().Valid() || v.Kind() == core.KindArray && !v.Array().Element().Valid() {
			return core.Codef(core.CodeInvalid, "invalid field or value")
		}
		encoded = core.AppendField(encoded[:0], id, v)
		h.Write(encoded)
		return nil
	}
	blob([]byte(b.Label))
	if b.Approved {
		number(1)
	} else {
		number(0)
	}
	number(uint64(len(b.Preconditions)))
	for _, p := range b.Preconditions {
		h.Write(p.Entity[:])
		number(p.Revision)
	}
	number(uint64(len(b.Commands)))
	for _, c := range b.Commands {
		h.Write(c.Field.Entity[:])
		number(uint64(c.Field.Component))
		if err := field(c.Field.Field, c.Value); err != nil {
			return [32]byte{}, err
		}
	}
	number(uint64(len(b.Remove)))
	for _, id := range b.Remove {
		h.Write(id[:])
	}
	left := core.MaxBatchCommands
	entity := func(cs []world.SceneComponent, limited bool) error {
		number(uint64(len(cs)))
		for _, c := range cs {
			if left -= 1 + len(c.Fields); limited && left < 0 {
				return core.Codef(core.CodeQuota, "too many spawn components or fields")
			}
			if !utf8.ValidString(c.Name) || c.Raw != nil && (len(c.Raw) == 0 || len(c.Fields) > 0) {
				return core.Codef(core.CodeInvalid, "invalid spawn component")
			}
			blob([]byte(c.Name))
			blob(c.Raw)
			number(uint64(len(c.Fields)))
			for _, f := range c.Fields {
				if err := field(f.ID, f.Value); err != nil {
					return err
				}
			}
		}
		return nil
	}
	number(uint64(len(b.Put)))
	for _, e := range b.Put {
		h.Write(e.ID[:])
		// Put holds what entities already are, not what the agent wrote.
		if err := entity(e.Components, false); err != nil {
			return [32]byte{}, err
		}
	}
	number(uint64(len(b.Spawns)))
	for _, cs := range b.Spawns {
		if err := entity(cs, true); err != nil {
			return [32]byte{}, err
		}
	}
	return [32]byte(h.Sum(nil)), nil
}

func (j *journal) requestSpace(now int64) error {
	if len(j.requests) >= maxRequests {
		for key, entry := range j.requests {
			if entry.expires <= now {
				delete(j.requests, key)
			}
		}
	}
	if len(j.requests) >= maxRequests {
		return core.Codef(core.CodeQuota, "too many live idempotency keys")
	}
	return nil
}

func (j *journal) remember(req *receipt, s step) {
	if req != nil {
		if j.requests == nil {
			j.requests = make(map[requestKey]requestIndex)
		}
		j.requests[req.requestKey] = requestIndex{req.Expires, s}
	}
}

func (j *journal) restoreRequest(r record, s step) error {
	req := r.Request
	if !req.valid() || req.Revision == 0 || req.Expires <= 0 || r.Direction != 0 || r.Remove ||
		len(req.Minted) != 0 && len(r.Entities) == 0 || len(req.Minted) == 0 && len(r.Entities) != 0 && len(r.Replaced) == 0 {
		return errors.New("invalid journal receipt")
	}
	now := time.Now().UnixMilli()
	if req.Expires <= now {
		return nil
	}
	if j.requests[req.requestKey].expires > now {
		return errors.New("duplicate journal receipt")
	}
	if len(req.Minted) != 0 {
		var sc struct{ Entities []struct{ ID uuid.UUID } }
		if err := json.Unmarshal(r.Entities, &sc); err != nil {
			return err
		}
		// A step that also rebuilt entities holds those beside the new ones.
		minted := make(map[uuid.UUID]bool, len(req.Minted))
		for _, id := range req.Minted {
			minted[id] = true
		}
		if len(minted) != len(req.Minted) || len(r.Replaced) == 0 && len(minted) != len(sc.Entities) {
			return errors.New("wrong minted UUID count")
		}
		for _, e := range sc.Entities {
			delete(minted, e.ID)
		}
		if len(minted) != 0 {
			return errors.New("minted UUID mismatches journal")
		}
	}
	if err := j.requestSpace(now); err != nil {
		return err
	}
	j.remember(req, s)
	return nil
}
