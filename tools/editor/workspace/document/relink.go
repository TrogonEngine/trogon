package document

import (
	"maps"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Relink brings the document's links table up to date with index: every
// entity this scene refers to outside itself is linked to the scene index
// says holds it now. Call it before saving when entities may have moved
// between rooms this document was not part of (a move rewrites the links
// of its own two rooms; see MoveTo). index must describe the open
// documents' current contents, not only the files on disk. A target index
// does not know keeps its link.
//
// It reports whether the links the document writes changed. A change
// marks the document dirty until it is saved. It is not an edit: there is
// nothing to undo, and journal replay restores the links of the last save,
// which the next Relink corrects again.
func (d *Document) Relink(index *world.RefIndex) (bool, error) {
	data, err := d.Snapshot()
	if err != nil {
		return false, err
	}
	st, _ := world.StoreOf(d.w)
	sc, err := world.ParseScene(data, st.Types(), nil)
	if err != nil {
		return false, err
	}
	before := sc.Links
	world.QualifyLinks(sc, st.Types(), func(id uuid.UUID) (uuid.UUID, bool) {
		if s, ok := index.Scene(id); ok && s != d.scene {
			return s, true
		}
		s, ok := d.links[id]
		return s, ok
	})
	if maps.Equal(before, sc.Links) {
		return false, nil
	}
	if d.links == nil {
		d.links = map[uuid.UUID]uuid.UUID{}
	}
	maps.Copy(d.links, sc.Links)
	d.relinked = true
	return true, nil
}
