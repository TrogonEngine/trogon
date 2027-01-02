// Package proposal turns a scoped model response into reviewable alternatives.
// A proposal contains data only. It cannot choose the target or modify a world.
package proposal

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxPrompt    = 1024 // Unicode code points
	MaxPlanBytes = 16 << 10
)

// Provider returns candidates for review. The caller owns document identity,
// revision checks, cancellation and the final decision to edit the scene.
type Provider interface {
	Propose(context.Context, Request) (Plan, error)
}

// Entity is the only scene context disclosed to a model. Coordinates are
// local to the parent, in metres and XYZ Euler degrees.
type Entity struct {
	Name     string     `json:"name"`
	Position [3]float32 `json:"position"`
	Rotation [3]float32 `json:"rotation"`
	Scale    [3]float32 `json:"scale"`
}

type Request struct {
	Evidence string `json:"evidence,omitempty"`
	Prompt   string `json:"prompt"`
	Entity   Entity `json:"entity"`
}

type Plan struct {
	Alternatives []Alternative `json:"alternatives"`
}

// Alternative specifies absolute values. Omitted properties retain the
// original values, even when comparing a second or third alternative.
type Alternative struct {
	Title     string      `json:"title"`
	Rationale string      `json:"rationale"`
	Name      *string     `json:"name,omitempty"`
	Position  *[3]float32 `json:"position,omitempty"`
	Rotation  *[3]float32 `json:"rotation,omitempty"`
	Scale     *[3]float32 `json:"scale,omitempty"`
}

func (a Alternative) ApplyTo(e Entity) Entity {
	if a.Name != nil {
		e.Name = *a.Name
	}
	if a.Position != nil {
		e.Position = *a.Position
	}
	if a.Rotation != nil {
		e.Rotation = *a.Rotation
	}
	if a.Scale != nil {
		e.Scale = *a.Scale
	}
	return e
}

// Keep labels single-line. Reject control and bidi override characters
// that could obscure the operation being approved.
func validText(s string, limit int, multiline bool) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, c := range s {
		if multiline && (c == '\n' || c == '\r' || c == '\t') {
			continue
		}
		if !unicode.IsPrint(c) && c != '\u200d' && c != '\u200c' {
			return false
		}
	}
	return true
}

func bounded(v [3]float32, limit float32) bool {
	for _, x := range v {
		if !(x >= -limit && x <= limit) {
			return false
		}
	}
	return true
}

func (r Request) Validate() error {
	if !validText(r.Prompt, MaxPrompt, true) {
		return fmt.Errorf("enter a prompt of 1 to %d characters", MaxPrompt)
	}
	if r.Evidence != "" && !validText(r.Evidence, MaxEvidence, true) {
		return errors.New("invalid playtest evidence")
	}
	return r.Entity.validate()
}

func (e Entity) validate() error {
	if e.Name != "" && (len(e.Name) > 256 || !validText(e.Name, 256, false)) {
		return errors.New("selection needs a printable name of at most 256 UTF-8 bytes")
	}
	if !bounded(e.Position, math.MaxFloat32) || !bounded(e.Rotation, math.MaxFloat32) || !bounded(e.Scale, math.MaxFloat32) {
		return errors.New("selection has an invalid transform")
	}
	return nil
}

// Validate checks a candidate against its original selection.
func (a Alternative) Validate(e Entity) error {
	if err := e.validate(); err != nil {
		return err
	}
	if sameEdit(a.ApplyTo(e), e) {
		return errors.New("proposal has no changes")
	}
	if !validText(a.Title, 64, false) || !validText(a.Rationale, 256, false) {
		return errors.New("provide a one-line title (64 characters) and rationale (256 characters)")
	}
	if a.Name != nil && (len(*a.Name) > 256 || !validText(*a.Name, 128, false)) {
		return errors.New("invalid name")
	}
	if a.Position != nil && !bounded(*a.Position, 1e6) {
		return errors.New("position exceeds 1,000,000 metres")
	}
	if a.Rotation != nil && !bounded(*a.Rotation, 360) {
		return errors.New("rotation must be between -360 and 360 degrees")
	}
	if a.Scale != nil {
		for _, x := range *a.Scale {
			if !(x >= 0.0001 && x <= 10000) {
				return errors.New("scale must be between 0.0001 and 10,000")
			}
		}
	}
	return nil
}

func sameEdit(a, b Entity) bool {
	if a.Name != b.Name || a.Position != b.Position || a.Scale != b.Scale {
		return false
	}
	for i, x := range a.Rotation {
		if math.Mod(float64(x)-float64(b.Rotation[i]), 360) != 0 {
			return false
		}
	}
	return true
}

func (p Plan) Validate(r Request) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if len(p.Alternatives) < 1 || len(p.Alternatives) > 3 {
		return errors.New("expected one to three alternatives")
	}
	for i, a := range p.Alternatives {
		if err := a.Validate(r.Entity); err != nil {
			return fmt.Errorf("alternative %d: %w", i+1, err)
		}
		after := a.ApplyTo(r.Entity)
		for _, prev := range p.Alternatives[:i] {
			if sameEdit(after, prev.ApplyTo(r.Entity)) {
				return errors.New("alternatives must propose different changes")
			}
		}
	}
	return nil
}

// Parse accepts one JSON object and no surrounding prose. json/v2 checks
// duplicate keys, exact array lengths, UTF-8 and case-sensitive names.
// Reject explicit null separately so it cannot silently zero a coordinate.
func Parse(data []byte, r Request) (Plan, error) {
	var p Plan
	if len(data) > MaxPlanBytes {
		return Plan{}, errors.New("proposal exceeds 16 KiB")
	}
	if err := json.Unmarshal(data, &p, json.RejectUnknownMembers(true)); err != nil {
		return Plan{}, errors.New("expected a JSON proposal with known fields and three numbers per vector")
	}
	if hasNull(data) {
		return Plan{}, errors.New("omit unchanged properties instead of using null")
	}
	if err := p.Validate(r); err != nil {
		return Plan{}, err
	}
	return p, nil
}

// hasNull reports an explicit null or unreadable token anywhere in data.
func hasNull(data []byte) bool {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		t, err := d.ReadToken()
		if err == io.EOF {
			return false
		}
		if err != nil || t.Kind() == 'n' {
			return true
		}
	}
}
