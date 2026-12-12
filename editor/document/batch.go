package document

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

// Batch describes one keyed undo step, either field commands with optional
// preconditions, or a list of new entities given by their components.
// SessionID attributes field edits. A reconnect may change it.
type Batch struct {
	AgentID, IdempotencyKey string
	SessionID               uint32
	Durability              string // "" follows the journal writer, "synced" waits for sync
	Label                   string
	Commands                []core.Command
	Preconditions           []core.Precondition
	Spawns                  [][]world.SceneComponent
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
	key := requestKey{b.AgentID, b.IdempotencyKey}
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
	req := &receipt{requestKey: key, Digest: hash, Expires: now.Add(24 * time.Hour).UnixMilli()}
	if len(b.Spawns) != 0 {
		err = d.spawnBatch(b, req)
	} else {
		err = d.edit(&core.Batch{
			Author: core.Author{Kind: core.AuthorAgent, ID: b.SessionID},
			Label:  b.Label, Commands: b.Commands, Preconditions: b.Preconditions,
		}, req)
	}
	if req.Revision == 0 {
		return BatchResult{}, err
	}
	if err == nil && b.Durability == "synced" {
		err = j.flush()
	}
	return BatchResult{Revision: req.Revision, Minted: req.Minted}, err
}

func (d *Document) spawnBatch(b Batch, req *receipt) error {
	sc := &world.Scene{}
	for _, components := range b.Spawns {
		// MarshalScene sorts both slices. Keep the caller's payload intact.
		cs := slices.Clone(components)
		for i := range cs {
			cs[i].Fields = slices.Clone(cs[i].Fields)
		}
		id := uuid.NewV4()
		req.Minted = append(req.Minted, id)
		sc.Entities = append(sc.Entities, world.SceneEntity{ID: id, Components: cs})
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
	if (len(b.Commands) == 0) == (len(b.Spawns) == 0) || len(b.Spawns) != 0 && len(b.Preconditions) != 0 {
		return [32]byte{}, core.Codef(core.CodeInvalid, "expected field commands with optional preconditions or spawns")
	}
	if max(len(b.Commands), len(b.Spawns), len(b.Preconditions)) > core.MaxBatchCommands {
		return [32]byte{}, core.Codef(core.CodeQuota, "batch too large")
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
	number(uint64(len(b.Spawns)))
	left := core.MaxBatchCommands
	for _, cs := range b.Spawns {
		number(uint64(len(cs)))
		for _, c := range cs {
			left -= 1 + len(c.Fields)
			if left < 0 {
				return [32]byte{}, core.Codef(core.CodeQuota, "too many spawn components or fields")
			}
			if !utf8.ValidString(c.Name) || c.Raw != nil && (len(c.Raw) == 0 || len(c.Fields) > 0) {
				return [32]byte{}, core.Codef(core.CodeInvalid, "invalid spawn component")
			}
			blob([]byte(c.Name))
			blob(c.Raw)
			number(uint64(len(c.Fields)))
			for _, f := range c.Fields {
				if err := field(f.ID, f.Value); err != nil {
					return [32]byte{}, err
				}
			}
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
		(len(req.Minted) != 0) != (len(r.Entities) != 0) {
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
		ids := slices.Clone(req.Minted)
		slices.SortFunc(ids, uuid.UUID.Compare)
		if len(ids) != len(sc.Entities) {
			return errors.New("wrong minted UUID count")
		}
		for i, id := range ids {
			if id != sc.Entities[i].ID {
				return errors.New("minted UUID mismatches journal")
			}
		}
	}
	if err := j.requestSpace(now); err != nil {
		return err
	}
	j.remember(req, s)
	return nil
}
