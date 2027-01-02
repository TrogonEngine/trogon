package gameplay

import (
	"fmt"
	"strings"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Keep untrusted entity names out of Mermaid syntax and use generated IDs.
func caption(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" ._-", r) {
			return r
		}
		return '_'
	}, s)
}

// Mermaid draws the graphs in a store, including connections across
// entities. Stable store order makes the text suitable for diffs.
func Mermaid(st world.Store) (string, error) {
	return MermaidTrace(st, nil)
}

// MermaidTrace highlights the executed operations and the edges taken in one
// tick. A queued send and a successful receive are separate events.
func MermaidTrace(st world.Store, traces map[uuid.UUID]Trace) (string, error) {
	var b, links strings.Builder
	b.WriteString("flowchart TD\n")
	if traces != nil {
		b.WriteString("  classDef visited fill:#19332f,stroke:#55d6ae,color:#effff9\n")
	}
	var channels uint32
	i := 0
	for idx := range st.Len() {
		obj := st.At(idx)
		g, ok := st.Get(obj, GraphComponentID).(*Graph)
		if !ok {
			continue
		}
		name := st.ID(obj).String()
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			name = n.Text.String()
		}
		nodes, err := Decode(g.Nodes)
		if err == nil {
			err = ValidateComponents(st, obj, nodes)
		}
		if err != nil {
			return "", fmt.Errorf("%s (%s): %w", name, st.ID(obj), err)
		}
		t, traced := traces[st.ID(obj)]
		if traced && t.Program != g.Nodes {
			return "", fmt.Errorf("%s: trace belongs to a different program", name)
		}
		fmt.Fprintf(&b, "  subgraph G%d[\"%s\"]\n", i, caption(name))
		for j, n := range nodes {
			id := fmt.Sprintf("G%dN%d", i, j+1)
			open, close := "[", "]"
			if n.Branch() {
				open, close = "{", "}"
			}
			if t.Visited&(1<<j) != 0 {
				close += ":::visited"
			}
			fmt.Fprintf(&b, "    %s%s\"%s\"%s\n", id, open, n.Instruction(), close)
			if n.HasChannel() {
				if channels&Signal(n.Channel) == 0 {
					fmt.Fprintf(&links, "  C%d((\"Channel %d\"))\n", n.Channel, n.Channel)
					channels |= Signal(n.Channel)
				}
				switch {
				case n.Op == Send && t.Passed&(1<<j) != 0:
					fmt.Fprintf(&links, "  %s ==>|sent| C%d\n", id, n.Channel)
				case n.Op == Send:
					fmt.Fprintf(&links, "  %s -.-> C%d\n", id, n.Channel)
				case t.Passed&(1<<j) != 0:
					fmt.Fprintf(&links, "  C%d ==>|received| %s\n", n.Channel, id)
				default:
					fmt.Fprintf(&links, "  C%d -. next tick .-> %s\n", n.Channel, id)
				}
			}
		}
		for j, n := range nodes {
			for k, dst := range []int{n.Next, n.Else} {
				if dst == 0 {
					continue
				}
				label := ""
				if n.Branch() {
					label = []string{"|yes|", "|no|"}[k]
				}
				arrow := "-->"
				if t.Visited&(1<<j) != 0 && (k == 0) == (t.Passed&(1<<j) != 0) {
					arrow = "==>"
				}
				fmt.Fprintf(&b, "    G%dN%d %s%s G%dN%d\n", i, j+1, arrow, label, i, dst)
			}
		}
		b.WriteString("  end\n")
		i++
	}
	if i == 0 {
		return "", fmt.Errorf("no gameplay.graph components in scene")
	}
	return b.String() + links.String(), nil
}
