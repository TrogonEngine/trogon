package assets

import (
	"fmt"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A failed group retains identities, never decoded candidate values. The
// next save can repair only the failed file, leaving its siblings untouched.
type retrySet struct{ guids []assets.GUID }

func (r *Registry) retryLocked(changed []assets.GUID) []assets.GUID {
	seen := make(map[assets.GUID]bool, len(changed))
	var out []assets.GUID
	add := func(g assets.GUID) {
		if !seen[g] {
			out = append(out, g)
			seen[g] = true
		}
	}
	for _, g := range changed {
		add(g)
	}
	// The failing texture might have been a new dependency and no longer
	// have a slot. Its parent still remembers the rejected group.
	groups := map[*retrySet]bool{}
	for _, i := range r.byGUID {
		if retry := r.slots[i].retry; retry != nil {
			groups[retry] = true
		}
	}
	// Two rejected groups can share a dependency without sharing a live
	// slot. Walk their transitive closure independent of map iteration order.
	links := make(map[assets.GUID][]*retrySet)
	for group := range groups {
		for _, g := range group.guids {
			links[g] = append(links[g], group)
		}
	}
	for i := 0; i < len(out); i++ {
		for _, group := range links[out[i]] {
			if !groups[group] {
				continue
			}
			delete(groups, group)
			for _, g := range group.guids {
				add(g)
			}
		}
	}
	slices.SortFunc(out, assets.GUID.Compare)
	return out
}

func dependencies(a assets.Asset) ([]assets.GUID, assets.Kind) {
	switch v := a.(type) {
	case *assets.Material:
		return v.Dependencies(), assets.KindTexture
	case *assets.Model:
		return v.Dependencies(), assets.KindInvalid
	}
	return nil, assets.KindInvalid
}

func (r *Registry) resultLocked(c completion) (assets.Asset, error) {
	a, err := c.t.result()
	sl := &r.slots[c.slot]
	if err == nil && sl.kind != assets.KindInvalid && a.Kind() != sl.kind {
		return nil, fmt.Errorf("%w: %s is a %s, requested as a %s", assets.ErrKind, sl.guid, a.Kind(), sl.kind)
	}
	return a, err
}

// publishLocked runs at a frame boundary. A reload waits only for its
// connected component, including both previous and proposed dependencies.
// All file reads and decoding stay on the loader tasks.
func (r *Registry) publishLocked(start time.Time, budget time.Duration) (int, []func(), []*ticket[loadKey, assets.Asset]) {
	r.stageDirty = false
	var starts []func()
	var slots []uint32
	for i := range r.staged {
		slots = append(slots, i)
	}
	slices.Sort(slots)
	// A changed parent may introduce previously unrequested dependencies.
	// Reserve them in the same scopes and wait for their validation too.
	failures := map[uint32]error{}
	// Dependencies outside the group that refuse a candidate. Repairing one
	// has to retry it.
	blockers := map[uint32][]assets.GUID{}
	for _, i := range slots {
		c := r.staged[i]
		if c.t == nil {
			continue
		}
		a, err := r.resultLocked(c)
		if err != nil {
			failures[i] = err
			continue
		}
		starts = append(starts, r.requestDepsLocked(&r.slots[i], a)...)
		deps, kind := dependencies(a)
		for _, g := range deps {
			j, found := r.byGUID[g]
			if !found {
				failures[i] = fmt.Errorf("%w: dependency %s", assets.ErrNotFound, g)
				blockers[i] = append(blockers[i], g)
				continue
			}
			if other, pending := r.staged[j]; pending {
				if other.t != nil && kind != assets.KindInvalid {
					if candidate, err := r.resultLocked(other); err == nil && candidate.Kind() != kind {
						failures[i] = fmt.Errorf("%w: dependency %s must be a %s", assets.ErrKind, g, kind)
					}
				}
				continue
			}
			child := &r.slots[j]
			switch {
			case child.load != nil:
				r.staged[j] = completion{}
				slots = append(slots, j)
			case child.state == assets.StateFailed:
				failures[i] = child.err
				blockers[i] = append(blockers[i], g)
			case kind != assets.KindInvalid && r.kindOf(child) != kind:
				failures[i] = fmt.Errorf("%w: dependency %s must be a %s", assets.ErrKind, g, kind)
				blockers[i] = append(blockers[i], g)
			}
		}
	}
	links := map[uint32][]uint32{}
	linked := map[*retrySet]uint32{}
	for _, i := range slots {
		sl := &r.slots[i]
		connect := func(j uint32) {
			if _, ok := r.staged[j]; ok && i != j {
				links[i] = append(links[i], j)
				links[j] = append(links[j], i)
			}
		}
		if sl.retry != nil {
			if first, ok := linked[sl.retry]; ok {
				connect(first)
			} else {
				linked[sl.retry] = i
			}
		}
		linkDeps := func(a assets.Asset) {
			deps, _ := dependencies(a)
			for _, g := range deps {
				connect(r.byGUID[g])
			}
		}
		linkDeps(sl.asset)
		if c := r.staged[i]; c.t != nil {
			if a, err := r.resultLocked(c); err == nil {
				linkDeps(a)
			}
		}
	}
	visited := map[uint32]bool{}
	touched := map[assets.ScopeID]bool{}
	n := 0
	for _, root := range slots {
		if visited[root] {
			continue
		}
		group := []uint32{root}
		visited[root] = true
		ready := true
		var failure error
		for k := 0; k < len(group); k++ {
			i := group[k]
			if r.staged[i].t == nil {
				ready = false
			}
			if failure == nil {
				failure = failures[i]
			}
			for _, j := range links[i] {
				if !visited[j] {
					visited[j] = true
					group = append(group, j)
				}
			}
		}
		if !ready {
			continue
		}
		// A good member that never had a version to keep does not wait for
		// the repair of the others.
		alone := func(i uint32) bool {
			if r.slots[i].asset != nil {
				return false
			}
			_, err := r.resultLocked(r.staged[i])
			return err == nil
		}
		var retry *retrySet
		if failure != nil {
			retry = &retrySet{}
			for _, i := range group {
				if alone(i) {
					continue
				}
				retry.guids = append(append(retry.guids, r.slots[i].guid), blockers[i]...)
			}
		}
		for _, i := range group {
			for s := range r.slots[i].holders {
				touched[s] = true
			}
			if failure != nil && alone(i) {
				r.slots[i].retry = nil
				starts = append(starts, r.applyLocked(r.staged[i], nil)...)
			} else {
				r.slots[i].retry = retry
				starts = append(starts, r.applyLocked(r.staged[i], failure)...)
			}
			delete(r.staged, i)
			n++
		}
		if budget > 0 && time.Since(start) >= budget {
			r.stageDirty = len(r.staged) > 0
			break
		}
	}
	var leave []*ticket[loadKey, assets.Asset]
	for s := range touched {
		leave = append(leave, r.pruneDepsLocked(s)...)
	}
	return n, starts, leave
}

// Mark from explicit requests. A shared texture lives until the last
// material, explicit request or pending replacement stops referring to it.
func (r *Registry) pruneDepsLocked(s assets.ScopeID) []*ticket[loadKey, assets.Asset] {
	sc := r.scopes[s]
	if len(sc.auto) == 0 {
		return nil
	}
	keep := map[uint32]bool{}
	var queue []uint32
	for i, n := range sc.holds {
		if !sc.auto[i] || n > 1 {
			queue = append(queue, i)
		}
	}
	visit := func(a assets.Asset) {
		deps, _ := dependencies(a)
		for _, g := range deps {
			i := r.byGUID[g]
			if sc.auto[i] && !keep[i] {
				keep[i] = true
				queue = append(queue, i)
			}
		}
	}
	for k := 0; k < len(queue); k++ {
		i := queue[k]
		visit(r.slots[i].asset)
		if c := r.staged[i]; c.t != nil {
			if a, err := r.resultLocked(c); err == nil {
				visit(a)
			}
		}
	}
	var leave []*ticket[loadKey, assets.Asset]
	for i := range sc.auto {
		if keep[i] {
			continue
		}
		delete(sc.auto, i)
		sc.holds[i]--
		if sc.holds[i] == 0 {
			delete(sc.holds, i)
		}
		if t := r.dropHolderLocked(i, s, 1); t != nil {
			leave = append(leave, t)
		}
	}
	return leave
}
