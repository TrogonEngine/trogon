package main

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func findGraph(graphs []graph, name string) (*graph, error) {
	if i := slices.IndexFunc(graphs, func(g graph) bool { return g.ID == name }); i >= 0 {
		return &graphs[i], nil
	}
	var found *graph
	for i, g := range graphs {
		if g.Name == name {
			if found != nil {
				return nil, fmt.Errorf("ambiguous graph %q, use its UUID", name)
			}
			found = &graphs[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("unknown graph %q", name)
	}
	return found, nil
}

type proposalOptions struct {
	entity       string
	line         int
	stage, batch bool
}

type ruleEdit struct {
	Entity string   `json:"entity"`
	Line   int      `json:"line"`
	Rules  []string `json:"rules"`
}

func (o proposalOptions) propose(path string, in io.Reader, out io.Writer, st world.Store, graphs []graph) error {
	if o.batch && (o.entity != "" || o.line != 0) {
		return fmt.Errorf("specify entity and line inside each -batch edit")
	}
	if !o.batch && o.entity == "" {
		return fmt.Errorf("provide -entity or -batch")
	}
	text, err := io.ReadAll(io.LimitReader(in, rulechange.MaxBytes+1))
	if err != nil {
		return err
	}
	if len(text) > rulechange.MaxBytes {
		return fmt.Errorf("rule source exceeds %d bytes", rulechange.MaxBytes)
	}
	var edits []ruleEdit
	if o.batch {
		if err := json.Unmarshal(text, &edits, json.RejectUnknownMembers(true)); err != nil {
			return fmt.Errorf("graph edits: %w", err)
		}
	} else {
		src := strings.TrimSuffix(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
		if strings.TrimSpace(src) == "" {
			return fmt.Errorf("provide new rules on standard input")
		}
		edits = []ruleEdit{{Entity: o.entity, Line: o.line, Rules: strings.Split(src, "\n")}}
	}
	p := make(rulechange.Proposal, len(edits))
	for i, edit := range edits {
		target, err := findGraph(graphs, edit.Entity)
		if err != nil {
			return err
		}
		if edit.Line < 0 || edit.Line > len(target.Rules) {
			return fmt.Errorf("rule number out of range for %s", target.Name)
		}
		lines := edit.Rules
		if edit.Line != 0 {
			if len(lines) != 1 {
				return fmt.Errorf("a line edit replaces exactly one rule")
			}
			lines = slices.Clone(target.Rules)
			lines[edit.Line-1] = edit.Rules[0]
		}
		p[i] = rulechange.Change{Entity: target.ID, Before: target.Rules, After: lines}
	}
	if _, err := p.Resolve(st); err != nil {
		return err
	}
	buf, err := json.Marshal(p)
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	if len(buf) > rulechange.MaxBytes {
		return fmt.Errorf("rule proposal exceeds %d bytes", rulechange.MaxBytes)
	}
	if o.stage {
		if err := core.WriteProjectFile(path+rulechange.Suffix, buf, nil); err != nil {
			return err
		}
	}
	_, err = out.Write(buf)
	return err
}
