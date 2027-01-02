package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Camera is where an editor view of a scene looks from. In the 2D view
// only the focus and the distance count.
type Camera struct {
	Focus    [3]float32 `json:"focus"`
	Distance float32    `json:"distance"`
	Yaw      float32    `json:"yaw,omitempty"`
	Pitch    float32    `json:"pitch,omitempty"`
	Ortho    bool       `json:"ortho,omitempty"` // no perspective
}

// SavedCamera is a camera position the user gave a name.
type SavedCamera struct {
	Name   string `json:"name"`
	Map    bool   `json:"map,omitempty"` // of the 2D view
	Camera Camera `json:"camera"`
}

// Cameras is the state of an editor's views of one scene. It belongs to the
// person, not to the scene, so it never goes into the scene file.
type Cameras struct {
	SchemaVersion int              `json:"schema_version"`
	Scene         *Camera          `json:"scene,omitempty"` // the 3D view as it was left
	Map           *Camera          `json:"map,omitempty"`   // the 2D view as it was left
	Saved         []SavedCamera    `json:"saved,omitempty"`
	Sets          []NamedSelection `json:"sets,omitempty"`
}

// NamedSelection is a group of objects that the user gave a name.
type NamedSelection struct {
	Name    string      `json:"name"`
	Objects []uuid.UUID `json:"objects"`
}

func (c Camera) check() error {
	for _, v := range []float32{c.Focus[0], c.Focus[1], c.Focus[2], c.Distance, c.Yaw, c.Pitch} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || math.Abs(float64(v)) > 1e7 {
			return errors.New("invalid editor camera")
		}
	}
	if c.Distance <= 0 {
		return errors.New("invalid editor camera distance")
	}
	return nil
}

func (c Cameras) check() error {
	if c.SchemaVersion != 1 {
		return errors.New("invalid editor cameras")
	}
	for _, cam := range []*Camera{c.Scene, c.Map} {
		if cam != nil {
			if err := cam.check(); err != nil {
				return err
			}
		}
	}
	for _, s := range c.Sets {
		if s.Name == "" || len(s.Objects) == 0 {
			return errors.New("named selection without a name or objects")
		}
	}
	for _, s := range c.Saved {
		if s.Name == "" {
			return errors.New("saved editor camera without a name")
		}
		if err := s.Camera.check(); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return nil
}

// CamerasPath names the camera file of scene, under root/.engine/cameras.
func CamerasPath(root, scene string) string {
	return filepath.Join(root, ".engine", "cameras", fmt.Sprintf("%x.json", sha256.Sum256([]byte(path.Clean(filepath.ToSlash(scene))))))
}

// WriteCameras replaces the camera file of scene atomically.
func WriteCameras(root, scene string, c Cameras) error {
	if err := c.check(); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	p := CamerasPath(root, scene)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(p, data)
}

// ReadCameras reads what WriteCameras left for scene. It wraps
// os.ErrNotExist when there is nothing.
func ReadCameras(root, scene string) (Cameras, error) {
	var c Cameras
	data, err := os.ReadFile(CamerasPath(root, scene))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Cameras{}, err
	}
	if err := c.check(); err != nil {
		return Cameras{}, err
	}
	return c, nil
}
