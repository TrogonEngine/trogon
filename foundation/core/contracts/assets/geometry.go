package assets

import (
	"fmt"
	"io/fs"
	"math"
	"path"
	"strings"
)

// GeometryRule replaces the streaming defaults for one mesh or all sources
// below a folder relative to the asset root. A folder of "." covers the root.
// Zero numeric values use the renderer defaults.
type GeometryRule struct {
	Mesh         GUID    `json:"mesh,omitzero"`
	Folder       string  `json:"folder,omitempty"`
	Disabled     bool    `json:"disabled,omitempty"`
	MinTriangles int     `json:"min_triangles,omitempty"`
	PageKiB      int     `json:"page_kib,omitempty"`
	PixelError   float32 `json:"pixel_error,omitempty"`
	DetailSlots  int     `json:"detail_slots,omitempty"`
}
type GeometryRules []GeometryRule

func (r GeometryRules) Validate() error {
	seen := map[GeometryRule]bool{}
	for i, v := range r {
		key := GeometryRule{Mesh: v.Mesh, Folder: v.Folder}
		switch {
		case (v.Folder == "") == v.Mesh.IsZero():
			return fmt.Errorf("geometry rule %d needs exactly one mesh or folder", i+1)
		case v.Folder != "" && (!fs.ValidPath(v.Folder) || strings.ContainsAny(v.Folder, "\\\x00")):
			return fmt.Errorf("invalid geometry folder %q", v.Folder)
		case seen[key]:
			return fmt.Errorf("duplicate geometry rule %d", i+1)
		case v.MinTriangles < 0 || v.PageKiB < 0 || v.PageKiB > 1024 || v.PixelError < 0 || v.PixelError > 4096 || math.IsNaN(float64(v.PixelError)) || v.DetailSlots < 0:
			return fmt.Errorf("invalid geometry budgets for rule %d", i+1)
		}
		seen[key] = true
	}
	return nil
}

// Resolve gives exact mesh rules priority over the most specific directory.
// A missing source path (for example a packed game) still allows GUID rules.
func (r GeometryRules) Resolve(id GUID, source string) GeometryRule {
	var best GeometryRule
	for _, v := range r {
		if !v.Mesh.IsZero() {
			if id == v.Mesh {
				return v
			}
			continue
		}
		if source == "" {
			continue
		}
		if v.Folder == "." || path.Dir(source) == v.Folder || strings.HasPrefix(source, v.Folder+"/") {
			if best.Folder == "" || best.Folder == "." || len(best.Folder) < len(v.Folder) {
				best = v
			}
		}
	}
	return best
}
