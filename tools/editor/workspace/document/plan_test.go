package document

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

type fakeRevisions map[uuid.UUID]uint64

func (f fakeRevisions) EntityRevision(id uuid.UUID) (uint64, error) {
	r, ok := f[id]
	if !ok {
		return 0, errors.New("no entity")
	}
	return r, nil
}

func TestPlanTokens(t *testing.T) {
	if NeedsPlan(50, 1) || !NeedsPlan(51, 0) || !NeedsPlan(0, 2) {
		t.Fatal("thresholds")
	}
	now := time.Unix(1000, 0)
	p := &Plans{Now: func() time.Time { return now }}
	revs := fakeRevisions{worldtest.ID(1): 3, worldtest.ID(2): 5}
	reads := []uuid.UUID{worldtest.ID(1), worldtest.ID(2)}
	digest := [32]byte{1}
	mint := func() string {
		t.Helper()
		tok, err := p.Mint(digest, reads, revs)
		must(t, err)
		return tok
	}

	tok := mint()
	must(t, p.Redeem(tok, digest, reads, revs))
	if err := p.Redeem(tok, digest, reads, revs); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal("a token was used twice", err)
	}
	if err := p.Redeem(mint(), [32]byte{2}, reads, revs); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal("a token redeemed for another batch", err)
	}

	revs[worldtest.ID(3)] = 1
	if err := p.Redeem(mint(), digest, append(slices.Clone(reads), worldtest.ID(3)), revs); core.CodeOf(err) != core.CodeConflict {
		t.Fatal("a token covered an entity its dry run did not read", err)
	}

	tok = mint()
	revs[worldtest.ID(2)]++
	if err := p.Redeem(tok, digest, reads, revs); core.CodeOf(err) != core.CodeConflict {
		t.Fatal("a write to the read set kept the token valid", err)
	}
	tok = mint()
	delete(revs, worldtest.ID(1))
	if err := p.Redeem(tok, digest, reads, revs); core.CodeOf(err) != core.CodeConflict {
		t.Fatal("a deleted read kept the token valid", err)
	}
	if _, err := p.Mint(digest, reads, revs); err == nil {
		t.Fatal("minted over a missing entity")
	}

	revs[worldtest.ID(1)] = 1
	tok = mint()
	now = now.Add(PlanTTL - time.Second)
	must(t, p.Redeem(tok, digest, reads, revs))
	tok = mint()
	now = now.Add(PlanTTL)
	if err := p.Redeem(tok, digest, reads, revs); core.CodeOf(err) != core.CodeConflict {
		t.Fatal("an expired token was accepted", err)
	}

	for range maxPlans + 5 {
		mint()
	}
	if len(p.plans) != maxPlans || len(p.order) != maxPlans {
		t.Fatal("outstanding plans not bounded", len(p.plans))
	}
}
