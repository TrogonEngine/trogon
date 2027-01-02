// Package code builds gameplay scenes, graphs and tests directly in Go.
// Ordinary Go functions, loops and constants compose a scene at build time.
// At run time only the engine's bounded operations execute.
package code

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

type Axis int

const (
	X Axis = iota
	Y
	Z
)

// Condition is evaluated each time the program reaches its branch.
type Condition struct{ node gameplay.Node }

func Start() Condition    { return Condition{gameplay.Node{Op: gameplay.Start}} }
func Interact() Condition { return Condition{gameplay.Node{Op: gameplay.Interact}} }
func Flag() Condition     { return Condition{gameplay.Node{Op: gameplay.Flag}} }
func Signal(channel int) Condition {
	return Condition{gameplay.Node{Op: gameplay.Receive, Channel: channel}}
}
func Every(ticks int) Condition {
	return Condition{gameplay.Node{Op: gameplay.Every, Value: float32(ticks)}}
}
func Below(axis Axis, value float32) Condition {
	return Condition{gameplay.Node{Op: gameplay.Below, Axis: int(axis), Value: value}}
}

// Step is an action or a branch. Steps may be reused across entities.
type Step struct {
	node     gameplay.Node
	yes, no  []Step
	guard    bool
	location string
}

// Capture locations only while constructing the program. The runner and
// captured scenes never need the Go sources or access to the filesystem.
func caller() string {
	_, file, line, ok := runtime.Caller(2)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s:%d", filepath.Base(file), line)
}

// If runs one arm and continues at the next step after the branch.
func If(test Condition, then ...Step) Step {
	return Step{location: caller(), node: test.node, yes: slices.Clone(then)}
}

func (s Step) Else(otherwise ...Step) Step {
	s.no = slices.Clone(otherwise)
	return s
}

// Require ends the current tick for this entity if the condition fails.
func Require(test Condition) Step { return Step{location: caller(), node: test.node, guard: true} }
func Toggle() Step                { return Step{location: caller(), node: gameplay.Node{Op: gameplay.Toggle}} }
func Send(channel int) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Send, Channel: channel}}
}
func Light(intensity float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Light, Value: intensity}}
}
func Move(axis Axis, delta float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Move, Axis: int(axis), Value: delta}}
}
func Approach(axis Axis, target, speed float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Approach, Axis: int(axis), Value: target, Speed: speed}}
}
func Set(axis Axis, value float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Set, Axis: int(axis), Value: value}}
}
func Turn(axis Axis, degrees float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Turn, Axis: int(axis), Value: degrees}}
}
func Scale(axis Axis, value float32) Step {
	return Step{location: caller(), node: gameplay.Node{Op: gameplay.Scale, Axis: int(axis), Value: value}}
}

// Call returns the Go constructor with resolved arguments for a compiled node.
func Call(n gameplay.Node) string {
	name := strings.ToUpper(n.Op[:1]) + n.Op[1:]
	if n.Op == gameplay.Receive {
		name = "Signal"
	}
	args := ""
	switch {
	case n.HasChannel():
		args = fmt.Sprint(n.Channel)
	case n.HasAxis():
		args = fmt.Sprintf("code.%c, %g", "XYZ"[n.Axis], n.Value)
		if n.Op == gameplay.Approach {
			args += fmt.Sprintf(", %g", n.Speed)
		}
	case n.HasValue():
		args = fmt.Sprint(n.Value)
	}
	return "code." + name + "(" + args + ")"
}

// Compile emits nodes backwards so both arms know their continuation,
// including when the inner branch is the last step of an outer arm.
func Compile(steps ...Step) ([]gameplay.Node, error) {
	return compile(steps, nil)
}

func compile(steps []Step, locations *[gameplay.MaxNodes]string) ([]gameplay.Node, error) {
	var nodes [gameplay.MaxNodes]gameplay.Node
	start, budget := len(nodes), len(nodes)
	var emit func([]Step, int) (int, error)
	emit = func(block []Step, next int) (int, error) {
		for _, s := range slices.Backward(block) {
			if budget == 0 {
				return 0, fmt.Errorf("graph exceeds %d operations", gameplay.MaxNodes)
			}
			budget--
			n := s.node
			n.Next = next
			if n.Branch() && !s.guard {
				if len(s.yes) == 0 {
					return 0, fmt.Errorf("If needs at least one step")
				}
				var err error
				if n.Else, err = emit(s.no, next); err != nil {
					return 0, err
				}
				if n.Next, err = emit(s.yes, next); err != nil {
					return 0, err
				}
			} else if s.no != nil {
				return 0, fmt.Errorf("Else requires If")
			}
			start--
			if locations != nil {
				locations[start] = s.location
			}
			nodes[start], next = n, start+1
		}
		return next, nil
	}
	if _, err := emit(steps, 0); err != nil {
		return nil, err
	}
	out := nodes[start:]
	for i := range out {
		if out[i].Next != 0 {
			out[i].Next -= start
		}
		if out[i].Else != 0 {
			out[i].Else -= start
		}
	}
	if err := gameplay.Validate(out); err != nil {
		return nil, err
	}
	return out, nil
}
