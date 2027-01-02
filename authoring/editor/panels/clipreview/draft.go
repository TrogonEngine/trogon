// Package clipreview exchanges one unsaved animation target with a local
// reviewer. Proposals edit a private copy and never write a scene or clip.
package clipreview

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/internal/draftreview"
)

type Draft struct {
	Revision string      `json:"revision"`
	Target   string      `json:"target"`
	Clip     entity.Clip `json:"clip"`
}

func Snapshot(c entity.Clip, target string) (Draft, error) {
	part, err := c.ForTarget(target)
	if err != nil {
		return Draft{}, err
	}
	if err = part.Validate(); err != nil {
		return Draft{}, err
	}
	return Draft{uuid.NewV7().String(), target, part.Clone()}, nil
}

type edit struct {
	Track  *int            `json:"track"`
	Frame  *int            `json:"frame"`
	Value  json.RawMessage `json:"value,omitempty"`
	Delete bool            `json:"delete,omitempty"`
}

type request struct {
	Op       string `json:"op"`
	Revision string `json:"revision,omitempty"`
	Name     string `json:"name,omitempty"`
	Keys     []edit `json:"keys,omitempty"`
}

type Proposal struct {
	Name    string
	Clip    entity.Clip
	Changes []string
}

func parse(data []byte) (request, error) {
	var req request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > draftreview.MaxRequest || !json.Valid(data) || dec.Decode(&req) != nil {
		return req, errors.New("expected an inspect or propose request")
	}
	return req, nil
}

func (d Draft) propose(req request) (Proposal, error) {
	if req.Op != "propose" || req.Revision == "" || req.Revision != d.Revision {
		return Proposal{}, errors.New("inspect the shared animation and supply its current revision")
	}
	if len(req.Keys) == 0 || len(req.Keys) > 256 || strings.TrimSpace(req.Name) == "" || len(req.Name) > 64 || strings.ContainsAny(req.Name, "\r\n\t\x00") {
		return Proposal{}, errors.New("supply a variation name up to 64 bytes and 1 to 256 key edits")
	}
	p := Proposal{Name: strings.TrimSpace(req.Name), Clip: d.Clip.Clone()}
	seen := map[[2]int]bool{}
	for _, k := range req.Keys {
		if k.Track == nil || k.Frame == nil || *k.Track < 0 || *k.Track >= len(p.Clip.Tracks) || *k.Frame < 0 || *k.Frame >= p.Clip.Frames {
			return Proposal{}, errors.New("use a zero-based track and frame in the shared clip")
		}
		track, frame := *k.Track, *k.Frame
		pair := [2]int{track, frame}
		if seen[pair] {
			return Proposal{}, errors.New("duplicate edit to the same key")
		}
		seen[pair] = true
		t := &p.Clip.Tracks[track]
		i := slices.IndexFunc(t.Keys, func(v entity.Key) bool { return v.Frame == frame })
		action := "Insert"
		detail := brief(k.Value)
		if k.Delete {
			if i < 0 || len(k.Value) != 0 {
				return Proposal{}, errors.New("delete requires an existing key and no value")
			}
			detail = brief(t.Keys[i].Value)
			t.Keys = slices.Delete(t.Keys, i, i+1)
			action = "Delete"
		} else {
			if len(k.Value) == 0 || string(k.Value) == "null" {
				return Proposal{}, errors.New("each key needs a field value")
			}
			if i >= 0 {
				detail = brief(t.Keys[i].Value) + " -> " + detail
				t.Keys[i].Value = slices.Clone(k.Value)
				action = "Change"
			} else {
				t.Set(entity.Key{Frame: frame, Value: k.Value})
			}
		}
		p.Changes = append(p.Changes, fmt.Sprintf("%s %s.%s at frame %d  %s", action, t.Component, t.Field, frame, detail))
	}
	if err := p.Clip.Validate(); err != nil {
		return Proposal{}, err
	}
	data, err := json.Marshal(p.Clip)
	if err != nil || len(data) > entity.MaxBytes {
		return Proposal{}, errors.New("variation exceeds the clip size limit")
	}
	return p, nil
}

func brief(value json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, value) != nil {
		return ""
	}
	if b.Len() <= 64 {
		return b.String()
	}
	return strings.ToValidUTF8(b.String()[:61], "") + "..."
}
