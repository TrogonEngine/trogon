package document

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Plan tokens guard large destructive batches (blueprint §10). A dry run
// of such a batch mints a token bound to the request's digest and to the
// revisions of what it read; the real batch must carry the token, and it
// is refused when the token expired, was already used, names a different
// request, reads anything the dry run did not, or anything in its read set
// was written since the dry run.

const (
	// PlanTTL is how long a plan token stays valid.
	PlanTTL = 10 * time.Minute
	// PlanDeleteLimit is the most entities a batch may delete without a
	// plan token; PlanAssetLimit is the most assets it may overwrite.
	PlanDeleteLimit = 50
	PlanAssetLimit  = 1
	// maxPlans bounds the outstanding tokens; the oldest go first.
	maxPlans = 1024
)

// NeedsPlan reports whether a batch that deletes this many entities and
// overwrites this many assets requires a plan token.
func NeedsPlan(deleted, overwritten int) bool {
	return deleted > PlanDeleteLimit || overwritten > PlanAssetLimit
}

// Revisions reads entity revisions; [core.CommandTarget] implements it.
// A missing entity is an error.
type Revisions interface {
	EntityRevision(id uuid.UUID) (uint64, error)
}

// Plans holds the outstanding plan tokens of one server. Its zero value is
// ready; it is safe for concurrent use.
type Plans struct {
	// Now replaces time.Now, for tests.
	Now func() time.Time

	mu    sync.Mutex
	plans map[string]plan
	order []string // mint order, for eviction
}

type plan struct {
	digest  [32]byte
	reads   map[uuid.UUID]uint64
	expires time.Time
}

func (p *Plans) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Mint records the revisions of reads, the entities the dry run read or
// would write or delete, and returns a token for the request digest.
func (p *Plans) Mint(digest [32]byte, reads []uuid.UUID, rev Revisions) (string, error) {
	pl := plan{digest: digest, reads: make(map[uuid.UUID]uint64, len(reads)), expires: p.now().Add(PlanTTL)}
	for _, id := range reads {
		r, err := rev.EntityRevision(id)
		if err != nil {
			return "", err
		}
		pl.reads[id] = r
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	token := "plan_" + hex.EncodeToString(b[:])
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.plans == nil {
		p.plans = make(map[string]plan)
	}
	for len(p.order) >= maxPlans {
		delete(p.plans, p.order[0])
		p.order = p.order[1:]
	}
	p.plans[token] = pl
	p.order = append(p.order, token)
	return token, nil
}

// Redeem consumes token for a request with digest that reads, writes or
// deletes reads now: the same request deletes more once something new hangs
// from what it deletes. The token is used up whatever the outcome, so a
// refused batch needs a new dry run.
func (p *Plans) Redeem(token string, digest [32]byte, reads []uuid.UUID, rev Revisions) error {
	p.mu.Lock()
	pl, ok := p.plans[token]
	if ok {
		delete(p.plans, token)
		for i, t := range p.order {
			if t == token {
				p.order = append(p.order[:i], p.order[i+1:]...)
				break
			}
		}
	}
	p.mu.Unlock()
	switch {
	case !ok:
		return core.Codef(core.CodeInvalid, "unknown or used plan token: run the batch with dry_run again")
	case !p.now().Before(pl.expires):
		return core.Codef(core.CodeConflict, "plan token expired: run the batch with dry_run again")
	case pl.digest != digest:
		return core.Codef(core.CodeInvalid, "plan token was issued for a different batch")
	}
	for id, want := range pl.reads {
		if got, err := rev.EntityRevision(id); err != nil || got != want {
			return core.Codef(core.CodeConflict, "entity %s changed since the dry run: run it again", id)
		}
	}
	for _, id := range reads {
		if _, ok := pl.reads[id]; !ok {
			return core.Codef(core.CodeConflict, "the dry run did not cover entity %s: run it again", id)
		}
	}
	return nil
}
