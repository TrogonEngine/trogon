package gameplay

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/foundation/core"
)

// Compile turns scene rules into a bounded forward program. Each line is an
// action, a guard ("require interact"), or a complete conditional such as
// "when signal 1 then toggle". Both arms of a conditional rejoin at the
// next line. Guards end the tick on failure unless given an else label.
// No scene objects are touched and invalid input does not intern strings.
func Compile(lines []string) ([]Node, error) {
	return compile(lines, nil)
}

// CompileMapped also returns the zero-based source rule for each generated
// operation. Editors can highlight the authored rule during a live trace.
func CompileMapped(lines []string) ([]Node, []int, error) {
	var source [MaxNodes]int
	nodes, err := compile(lines, &source)
	return nodes, source[:len(nodes)], err
}

func compile(lines []string, source *[MaxNodes]int) ([]Node, error) {
	if len(lines) > MaxNodes {
		return nil, fmt.Errorf("at most %d rules", MaxNodes)
	}
	type jump struct {
		line, index int
		no          bool
		label       string
	}
	var jumps []jump
	labels := map[string]int{"end": 0}
	nodes := make([]Node, 0, len(lines))
	for i, line := range lines {
		fail := func(err error) ([]Node, error) { return nil, fmt.Errorf("rule %d: %w", i+1, err) }
		if len(line) > core.MaxTextLen {
			return nil, fmt.Errorf("rule %d exceeds %d bytes", i+1, core.MaxTextLen)
		}
		if !utf8.ValidString(line) || strings.ContainsAny(line, "\r\n") {
			return nil, fmt.Errorf("rule %d must be one UTF-8 line", i+1)
		}
		w := strings.Fields(line)
		base := len(nodes)
		if len(w) > 0 && strings.HasSuffix(w[0], ":") {
			name := strings.TrimSuffix(w[0], ":")
			if _, exists := labels[name]; exists || name == "" {
				return nil, fmt.Errorf("rule %d: duplicate or invalid label %q", i+1, name)
			}
			labels[name] = base + 1
			w = w[1:]
		}
		if len(w) == 0 {
			return nil, fmt.Errorf("rule %d is empty", i+1)
		}
		if w[0] == "when" {
			body, err := conditional(w)
			if err != nil {
				return fail(err)
			}
			for j := range body {
				body[j].Next += base
				if body[j].Else != 0 {
					body[j].Else += base
				}
			}
			nodes = append(nodes, body...)
		} else {
			guard := w[0] == "require"
			if guard {
				w = w[1:]
			}
			if guard && len(w) >= 2 && w[len(w)-2] == "else" {
				jumps = append(jumps, jump{i + 1, base, true, w[len(w)-1]})
				w = w[:len(w)-2]
			}
			if len(w) >= 2 && w[len(w)-2] == "->" {
				jumps = append(jumps, jump{i + 1, base, false, w[len(w)-1]})
				w = w[:len(w)-2]
			}
			n, err := instruction(w, guard)
			if err != nil {
				return fail(err)
			}
			n.Next = base + 2
			nodes = append(nodes, n)
		}
		if len(nodes) > MaxNodes {
			return nil, fmt.Errorf("rule %d exceeds the limit of %d compiled operations", i+1, MaxNodes)
		}
		if source != nil {
			for j := base; j < len(nodes); j++ {
				source[j] = i
			}
		}
	}
	for i := range nodes {
		if nodes[i].Next == len(nodes)+1 {
			nodes[i].Next = 0
		}
		if nodes[i].Else == len(nodes)+1 {
			nodes[i].Else = 0
		}
	}
	for _, j := range jumps {
		dst, ok := labels[j.label]
		if !ok || dst != 0 && dst <= j.index+1 {
			return nil, fmt.Errorf("rule %d: expected a later label or end, got %q", j.line, j.label)
		}
		if j.no {
			nodes[j.index].Else = dst
		} else {
			nodes[j.index].Next = dst
		}
	}
	return nodes, Validate(nodes)
}

// Relative destinations are one-based. The slot following the last
// instruction is resolved to the next rule or end of tick by Compile.
func conditional(w []string) ([]Node, error) {
	k := slices.Index(w, "then")
	if k < 2 {
		return nil, fmt.Errorf("expected when <condition> then <action>")
	}
	test, err := instruction(w[1:k], true)
	if err != nil {
		return nil, err
	}
	w = w[k+1:]
	k = slices.Index(w, "else")
	if k < 0 {
		k = len(w)
	}
	yes, err := instruction(w[:k], false)
	if err != nil {
		return nil, err
	}
	test.Next, test.Else = 2, 3
	yes.Next = 3
	if k == len(w) {
		return []Node{test, yes}, nil
	}
	no, err := instruction(w[k+1:], false)
	if err != nil {
		return nil, err
	}
	yes.Next, no.Next = 4, 4
	return []Node{test, yes, no}, nil
}

func instruction(w []string, condition bool) (Node, error) {
	kind := "action"
	if condition {
		kind = "condition"
	}
	bad := func() (Node, error) { return Node{}, fmt.Errorf("invalid %s %q", kind, strings.Join(w, " ")) }
	if len(w) == 0 {
		return bad()
	}
	n := Node{Op: w[0]}
	if n.Op == "signal" {
		n.Op = Receive
	} else if n.Op == Receive {
		return bad()
	}
	if n.Branch() != condition {
		return bad()
	}
	args := w[1:]
	if n.HasAxis() {
		if len(args) == 0 || len(args[0]) != 1 {
			return bad()
		}
		n.Axis = strings.Index("xyz", args[0])
		if n.Axis < 0 {
			return bad()
		}
		args = args[1:]
	}
	var err error
	if n.HasChannel() {
		if len(args) != 1 {
			return bad()
		}
		n.Channel, err = strconv.Atoi(args[0])
	} else if n.HasValue() {
		if n.Op == Approach {
			if len(args) != 3 || args[1] != "by" {
				return bad()
			}
			speed, e := strconv.ParseFloat(args[2], 32)
			if e != nil {
				return bad()
			}
			n.Speed = float32(speed)
			args = args[:1]
		}
		if len(args) != 1 {
			return bad()
		}
		v, e := strconv.ParseFloat(args[0], 32)
		n.Value, err = float32(v), e
	} else if len(args) != 0 {
		return bad()
	}
	if err != nil {
		return bad()
	}
	if err := Validate([]Node{n}); err != nil {
		return Node{}, err
	}
	return n, nil
}

// Instruction returns the rule text for a validated operation without its edges.
func (n Node) Instruction() string {
	op := n.Op
	if op == Receive {
		op = "signal"
	}
	if n.HasChannel() {
		return op + " " + strconv.Itoa(n.Channel)
	}
	if n.HasAxis() {
		op += " " + string("xyz"[n.Axis])
	}
	if n.HasValue() {
		op += " " + strconv.FormatFloat(float64(n.Value), 'g', -1, 32)
	}
	if n.Op == Approach {
		op += " by " + strconv.FormatFloat(float64(n.Speed), 'g', -1, 32)
	}
	return op
}

// Format emits readable rules. Collapse a conditional only if its arms
// are private and rejoin at the following rule. Other forward branches
// get labels, so even shared destinations round-trip without duplication.
func Format(nodes []Node) ([]string, error) {
	if err := Validate(nodes); err != nil {
		return nil, err
	}
	refs := [MaxNodes + 1]int{}
	for _, n := range nodes {
		refs[n.Next]++
		refs[n.Else]++
	}
	label := func(id int) string {
		if id == 0 {
			return "end"
		}
		return "step" + strconv.Itoa(id)
	}
	next := func(i int) int {
		if i >= len(nodes) {
			return 0
		}
		return i + 1
	}
	var lines []string
	var starts []int
	var named [MaxNodes + 1]bool
	for i := 0; i < len(nodes); i++ {
		starts = append(starts, i+1)
		n := nodes[i]
		line := n.Instruction()
		if n.Branch() && i+1 < len(nodes) && n.Next == i+2 && refs[i+2] == 1 && !nodes[i+1].Branch() && n.Else == next(i+2) {
			yes := nodes[i+1]
			if yes.Next == n.Else {
				lines = append(lines, "when "+line+" then "+yes.Instruction())
				i++
				continue
			}
			if i+2 < len(nodes) && refs[i+3] == 1 && !nodes[i+2].Branch() && yes.Next == next(i+3) && nodes[i+2].Next == yes.Next {
				lines = append(lines, "when "+line+" then "+yes.Instruction()+" else "+nodes[i+2].Instruction())
				i += 2
				continue
			}
		}
		if n.Branch() {
			line = "require " + line
		}
		if n.Next != next(i+1) {
			line += " -> " + label(n.Next)
			named[n.Next] = true
		}
		if n.Else != 0 {
			line += " else " + label(n.Else)
			named[n.Else] = true
		}
		lines = append(lines, line)
	}
	for i, id := range starts {
		if named[id] {
			lines[i] = label(id) + ": " + lines[i]
		}
	}
	return lines, nil
}

// Encode writes the same rules an agent edits in the scene.
func Encode(nodes []Node) (core.Array, error) {
	lines, err := Format(nodes)
	if err != nil {
		return core.Array{}, err
	}
	return storeRules(lines)
}

// EncodeRules validates a complete program before interning any text.
// It preserves the author's labels and spacing for text editors and diffs.
func EncodeRules(lines []string) (core.Array, error) {
	if _, err := Compile(lines); err != nil {
		return core.Array{}, err
	}
	return storeRules(lines)
}

func storeRules(lines []string) (core.Array, error) {
	items := make([]core.Value, len(lines))
	for i, line := range lines {
		t, err := core.NewText(line)
		if err != nil {
			return core.Array{}, err
		}
		items[i] = core.TextValue(t)
	}
	return core.NewArray(core.KindText, items)
}

// Rules returns the original authored lines, preserving labels and whitespace.
func Rules(data core.Array) ([]string, error) {
	if data.Element() != core.KindText || data.Len() > MaxNodes {
		return nil, fmt.Errorf("invalid gameplay rules array")
	}
	lines := make([]string, data.Len())
	for i := range lines {
		lines[i] = data.At(i).Text().String()
	}
	return lines, nil
}

// Decode returns a new editable copy of the compiled rules.
func Decode(data core.Array) ([]Node, error) {
	lines, err := Rules(data)
	if err != nil {
		return nil, err
	}
	return Compile(lines)
}
