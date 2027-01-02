package graphedit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
)

// Limits on a proposal.
const (
	MaxProposalBytes = 16 << 10
	MaxChanges       = 64
)

// Edit is a proposed change to one graph: new values for constants and new
// sources for op pins. Base is the digest of the graph it was made
// against. Author names who proposed it, such as an agent or a person.
type Edit struct {
	Base    string    `json:"base"`
	Author  string    `json:"author"`
	Set     []Set     `json:"set,omitempty"`
	Connect []Connect `json:"connect,omitempty"`
}

// Set gives a constant node a new value of the same type.
type Set struct {
	Node   string         `json:"node"`
	Scalar *int64         `json:"scalar,omitzero"`
	Bounds *graphfile.Box `json:"bounds,omitzero"`
}

// Connect feeds Pin of the op node Node from the node From.
type Connect struct {
	Node string `json:"node"`
	Pin  string `json:"pin"`
	From string `json:"from"`
}

// ParseProposal reads one JSON edit with no surrounding text and checks it
// against the current graph as Propose does.
func ParseProposal(data []byte, current *Graph) (*Proposal, error) {
	if len(data) > MaxProposalBytes {
		return nil, reject(Malformed, "proposal exceeds 16 KiB")
	}
	var e Edit
	if err := json.Unmarshal(data, &e, json.RejectUnknownMembers(true)); err != nil {
		return nil, reject(Malformed, "expected one JSON edit with known fields")
	}
	return Propose(e, current)
}

// Propose validates an edit before anything runs. It rejects, in order:
// an edit made against another graph (Stale); a malformed edit; nodes and
// pins the graph lacks (UnknownNode, UnknownPin); an edited graph the
// procedural compiler refuses, such as a type mismatch or a cycle
// (InvalidGraph); and parameters outside their op's bounds (OutOfRange).
// Each rejection names the nodes at fault.
func Propose(e Edit, current *Graph) (*Proposal, error) {
	if current == nil {
		return nil, errors.New("no graph to edit")
	}
	base := current.Digest()
	if !isDigest(e.Base) {
		return nil, reject(Malformed, "base must be a graph digest")
	}
	if e.Base != base {
		return nil, reject(Stale, "the graph changed since the proposal was made; compare against the current graph")
	}
	if !validText(e.Author, maxName) {
		return nil, reject(Malformed, "author needs one line of up to 64 characters")
	}
	if n := len(e.Set) + len(e.Connect); n == 0 || n > MaxChanges {
		return nil, reject(Malformed, fmt.Sprintf("proposal needs 1 to %d changes", MaxChanges))
	}
	e.Set = slices.Clone(e.Set)
	e.Connect = slices.Clone(e.Connect)
	slices.SortFunc(e.Set, func(a, b Set) int { return strings.Compare(a.Node, b.Node) })
	slices.SortFunc(e.Connect, func(a, b Connect) int {
		return cmp.Or(strings.Compare(a.Node, b.Node), strings.Compare(a.Pin, b.Pin))
	})

	g := current.clone()
	var changes []string
	for i, s := range e.Set {
		if i > 0 && e.Set[i-1].Node == s.Node {
			return nil, reject(Malformed, "node set twice", s.Node)
		}
		n := g.node(s.Node)
		switch {
		case n == nil:
			return nil, reject(UnknownNode, "no such node", s.Node)
		case n.Op != "":
			return nil, reject(Malformed, "only constants can be set; connect pins to change a call", s.Node)
		case (s.Scalar == nil) == (s.Bounds == nil):
			return nil, reject(Malformed, "give exactly one of scalar and bounds", s.Node)
		case (s.Scalar != nil) != (n.Scalar != nil):
			return nil, reject(Malformed, fmt.Sprintf("value type differs from the constant's %s", n.Value().Type), s.Node)
		}
		was := valueString(n)
		if s.Scalar != nil {
			v := *s.Scalar
			n.Scalar = &v
		} else {
			b := *s.Bounds
			n.Bounds = &b
		}
		if now := valueString(n); now != was {
			changes = append(changes, fmt.Sprintf("set %s: %s -> %s", n.ID, was, now))
		}
	}
	for i, c := range e.Connect {
		if i > 0 && e.Connect[i-1].Node == c.Node && e.Connect[i-1].Pin == c.Pin {
			return nil, reject(Malformed, fmt.Sprintf("pin %s connected twice", c.Pin), c.Node)
		}
		n := g.node(c.Node)
		if n == nil {
			return nil, reject(UnknownNode, "no such node", c.Node)
		}
		o, ok := op(n.Op)
		if !ok {
			return nil, reject(UnknownPin, fmt.Sprintf("constant has no pin %q", c.Pin), c.Node)
		}
		k := slices.IndexFunc(o.In, func(p procedural.Pin) bool { return p.Name == c.Pin })
		if k < 0 {
			return nil, reject(UnknownPin, fmt.Sprintf("%s has no pin %q", opKind(n.Op), c.Pin), c.Node)
		}
		if g.node(c.From) == nil {
			return nil, reject(UnknownNode, fmt.Sprintf("no node %q to connect to pin %s", c.From, c.Pin), c.Node, c.From)
		}
		if was := n.Inputs[k]; was != c.From {
			n.Inputs[k] = c.From
			changes = append(changes, fmt.Sprintf("connect %s.%s: %s -> %s", n.ID, c.Pin, was, c.From))
		}
	}
	if len(changes) == 0 {
		return nil, reject(Malformed, "the proposal changes nothing")
	}
	if r := g.Check(); r != nil {
		return nil, r
	}
	canonical, err := json.Marshal(e, json.Deterministic(true))
	if err != nil {
		return nil, errors.New("could not encode proposal")
	}
	sum := sha256.Sum256(canonical)
	return &Proposal{graph: g, preview: Preview{
		Author: e.Author, Base: base, Graph: g.Digest(), Changes: changes,
		Digest: hex.EncodeToString(sum[:]),
	}}, nil
}

func isDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// Preview is what the user reviews next to a comparison. Author is
// untrusted text.
type Preview struct {
	Author  string
	Base    string   // digest of the graph the edit applies to
	Graph   string   // digest of the edited graph
	Changes []string // one line per changed constant or pin
	// Digest identifies the exact edit. The user approves it.
	Digest string
}

func (p Preview) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "proposal by %s\nbase %s\n", p.Author, p.Base)
	for _, c := range p.Changes {
		b.WriteString(c + "\n")
	}
	fmt.Fprintf(&b, "graph %s\ndigest %s\n", p.Graph, p.Digest)
	return b.String()
}

// Proposal is a validated, inert edit. It cannot run, save, compare or
// apply itself: Bench.Compare reads it, and the edited graph leaves it
// only through Approve.
type Proposal struct {
	preview Preview
	graph   *Graph
}

// Preview returns a copy of the summary to show before approval.
func (p *Proposal) Preview() Preview {
	v := p.preview
	v.Changes = slices.Clone(v.Changes)
	return v
}

// Approval records the user's decision on one previewed proposal. The
// editor creates it when the user accepts; a proposal cannot contain one.
type Approval struct {
	Digest string
}

// Approve returns the canonical bytes of the edited graph once the user
// has approved the previewed digest and the graph the caller holds is
// still the one the edit was made against. The caller saves or applies the
// bytes; Approve writes nothing.
func (p *Proposal) Approve(a Approval, current *Graph) ([]byte, error) {
	if p == nil || p.graph == nil {
		return nil, errors.New("no proposal to approve")
	}
	if a.Digest == "" || a.Digest != p.preview.Digest {
		return nil, errors.New("approval does not match the previewed proposal")
	}
	if current == nil || current.Digest() != p.preview.Base {
		return nil, reject(Stale, "the graph changed since the proposal was compared")
	}
	return p.graph.Encode()
}
