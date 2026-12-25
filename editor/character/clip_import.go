package character

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// ClipChoice identifies an animation by source and index, including when a
// file contains unnamed clips or two clips have the same name.
type ClipChoice struct {
	Source, Name string
	Index        int
	digest       [32]byte
}

// Clips scans the project's animations directory and the worn parts.
// Keep working choices visible when a different file is malformed.
func (e *Editor) Clips() ([]ClipChoice, error) { return e.Cast().Clips() }

// Clips lists the motion a cast character can play, as [Editor.Clips] does.
func (c *Cast) Clips() ([]ClipChoice, error) {
	root, err := os.OpenRoot(c.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := c.Preset.sources()
	entries, err := fs.ReadDir(root.FS(), "animations")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, en := range entries {
		name := path.Join("animations", en.Name())
		if en.Type().IsRegular() && IsSource(name) && !slices.Contains(files, name) {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	var choices []ClipChoice
	var first error
	for _, file := range files {
		doc, sum, err := loadMotion(root, file)
		if err != nil {
			if first == nil {
				first = fmt.Errorf("%s: %w", file, err)
			}
			continue
		}
		for i, clip := range doc.Animations {
			if clip == nil {
				continue
			}
			name := clip.Name
			if name == "" {
				name = fmt.Sprintf("Animation %d", i+1)
			}
			choices = append(choices, ClipChoice{Source: file, Name: name, Index: i, digest: sum})
		}
	}
	return choices, first
}

func loadMotion(root *os.Root, name string) (doc *gltf.Document, sum [32]byte, err error) {
	if !fs.ValidPath(name) || !IsSource(name) {
		return nil, sum, errors.New("expected a project glTF or GLB")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, sum, err
	}
	defer f.Close()
	const limit = 64 << 20
	st, err := f.Stat()
	if err != nil {
		return nil, sum, err
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, sum, errors.New("expected a regular file up to 64 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, sum, err
	}
	if len(data) > limit {
		return nil, sum, errors.New("file exceeds 64 MiB")
	}
	// Some malformed glTF arrays contain null buffers. Treat decoder
	// panics as import errors and never open a journal transaction for them.
	defer func() {
		if recover() != nil {
			doc = nil
			err = errors.New("invalid glTF structure")
		}
	}()
	doc = new(gltf.Document)
	if err := gltf.NewDecoderFS(bytes.NewReader(data), noFS{}).Decode(doc); err != nil {
		return nil, sum, err
	}
	if doc.Asset.Version != "2.0" {
		return nil, sum, errors.New("expected glTF 2.0")
	}
	return doc, sha256.Sum256(data), nil
}

// SetClip imports a clip in one undo step. A nil choice removes it. The
// line's other motion, face, audio and duration are left intact.
func (e *Editor) SetClip(line string, choice *ClipChoice) error {
	clip, err := e.loadChoice(choice)
	if err != nil {
		return err
	}
	return e.Edit("Set motion clip", func(p *Preset) error {
		for i := range p.Lines {
			if p.Lines[i].ID == line {
				p.Lines[i].Clip = clip
				return nil
			}
		}
		return fmt.Errorf("missing line %q", line)
	})
}

func importMotion(d *gltf.Document, choice ClipChoice) (out *BodyClip, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = errors.New("invalid glTF animation data")
		}
	}()
	if choice.Index < 0 || choice.Index >= len(d.Animations) || d.Animations[choice.Index] == nil {
		return nil, errors.New("missing animation")
	}
	src := d.Animations[choice.Index]
	if len(src.Channels) == 0 || len(src.Channels) > maxClipChannels {
		return nil, errors.New("invalid channel count")
	}
	c := &BodyClip{Source: choice.Source, Name: choice.Name}
	left := maxClipKeys
	names := map[string]int{}
	for _, node := range d.Nodes {
		if node != nil {
			names[node.Name]++
		}
	}
	for i, ch := range src.Channels {
		if ch == nil || ch.Sampler < 0 || ch.Sampler >= len(src.Samplers) || src.Samplers[ch.Sampler] == nil || ch.Target.Node == nil || *ch.Target.Node < 0 || *ch.Target.Node >= len(d.Nodes) {
			return nil, fmt.Errorf("invalid channel %d", i)
		}
		node := d.Nodes[*ch.Target.Node]
		if node == nil || node.Name == "" || names[node.Name] != 1 || node.MatrixOrDefault() != gltf.DefaultMatrix {
			return nil, fmt.Errorf("channel %d needs a unique named TRS node", i)
		}
		sampler := src.Samplers[ch.Sampler]
		if sampler.Interpolation != gltf.InterpolationLinear && sampler.Interpolation != gltf.InterpolationStep {
			return nil, fmt.Errorf("%s: use linear or step interpolation", node.Name)
		}
		channel := ClipChannel{Joint: node.Name, Path: string(ch.Target.Path), Step: sampler.Interpolation == gltf.InterpolationStep}
		keys, err := readMotionKeys(d, node, ch.Target.Path, sampler, left)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", node.Name, err)
		}
		left -= len(keys)
		channel.Keys = keys
		c.Channels = append(c.Channels, channel)
	}
	return c, nil
}

func readMotionKeys(d *gltf.Document, node *gltf.Node, property gltf.TRSProperty, s *gltf.AnimationSampler, limit int) ([]ClipKey, error) {
	read := func(i int, kind gltf.AccessorType) (any, error) {
		if i < 0 || i >= len(d.Accessors) {
			return nil, errors.New("missing animation accessor")
		}
		a := d.Accessors[i]
		if a == nil || a.Type != kind || a.ComponentType != gltf.ComponentFloat || a.Normalized || a.Count < 1 || a.Count > limit {
			return nil, fmt.Errorf("invalid or excessive animation accessor %d", i)
		}
		return modeler.ReadAccessor(d, a, nil)
	}
	data, err := read(s.Input, gltf.AccessorScalar)
	if err != nil {
		return nil, err
	}
	times := data.([]float32)
	keys := make([]ClipKey, len(times))
	for i, t := range times {
		keys[i].Tick = t * TickRate
	}
	switch property {
	case gltf.TRSRotation:
		raw, err := read(s.Output, gltf.AccessorVec4)
		if err != nil {
			return nil, err
		}
		rotations := raw.([][4]float32)
		if len(rotations) != len(keys) {
			return nil, errors.New("rotation key count mismatch")
		}
		b := node.RotationOrDefault()
		bind := quaternion([4]float32{float32(b[0]), float32(b[1]), float32(b[2]), float32(b[3])})
		if !(math.Abs(float64(bind.Len())-1) < 0.001) {
			return nil, errors.New("invalid bind rotation")
		}
		inv := bind.Normalize().Conjugate()
		for i, v := range rotations {
			q := inv.Mul(quaternion(v))
			if !(math.Abs(float64(q.Len())-1) <= .001) {
				return nil, fmt.Errorf("invalid rotation key %d", i)
			}
			keys[i].Value = xyzw(q.Scale(1 / q.Len()))
		}
		alignRotations(keys)
	case gltf.TRSTranslation, gltf.TRSScale:
		raw, err := read(s.Output, gltf.AccessorVec3)
		if err != nil {
			return nil, err
		}
		vectors := raw.([][3]float32)
		if len(vectors) != len(keys) {
			return nil, errors.New("vector key count mismatch")
		}
		offset, scale := node.TranslationOrDefault(), node.ScaleOrDefault()
		for i, v := range vectors {
			for j, x := range v {
				if property == gltf.TRSTranslation {
					keys[i].Value[j] = x - float32(offset[j])
				} else {
					if scale[j] == 0 {
						return nil, errors.New("zero bind scale")
					}
					keys[i].Value[j] = x / float32(scale[j])
				}
			}
		}
	default:
		return nil, fmt.Errorf("unsupported motion channel %q", property)
	}
	return keys, nil
}

func (e *Editor) loadChoice(choice *ClipChoice) (*BodyClip, error) { return e.Cast().Clip(choice) }

// Clip reads a chosen motion and maps it to the project's joint names. A nil
// choice is no motion.
func (c *Cast) Clip(choice *ClipChoice) (*BodyClip, error) {
	var clip *BodyClip
	if choice != nil {
		root, err := os.OpenRoot(c.root)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		d, sum, err := loadMotion(root, choice.Source)
		if err != nil {
			return nil, err
		}
		if sum != choice.digest {
			return nil, fmt.Errorf("%s changed, reopen the clip list", choice.Source)
		}
		clip, err = importMotion(d, *choice)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", choice.Source, choice.Name, err)
		}
	}

	if clip != nil {
		for i := range clip.Channels {
			ch := &clip.Channels[i]
			ch.Joint = c.Preset.ProjectJoint(ch.Joint)
		}
	}
	return clip, nil
}

// PreviewClip tries a replacement on a private copy without touching history.
func (e *Editor) PreviewClip(line string, choice ClipChoice) (*Audition, error) {
	clip, err := e.loadChoice(&choice)
	if err != nil {
		return nil, err
	}
	p := *e.preset
	p.Lines = slices.Clone(p.Lines)
	for i := range p.Lines {
		if p.Lines[i].ID == line {
			p.Lines[i].Clip = clip
			p.Machine = nil // a line preview never resumes the graph
			return StartAudition(e.fsys, &p, line)
		}
	}
	return nil, fmt.Errorf("missing line %q", line)
}
