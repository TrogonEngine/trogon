package studio

import "image"

// addWords are other names that people type to find an object.
var addWords = map[string]string{
	"Cube": "box block", "Sphere": "ball", "Floor": "plane ground", "Point light": "lamp bulb", "Spot light": "lamp torch", "Sun": "light directional day",
	"Camera": "view", "Empty": "marker group null", "Terrain": "ground land hills", "Tile": "wall floor block", "Goal": "flag end", "Player": "person start",
}

// showAdd opens the list of new objects. Typing searches it.
func (e *studio) showAdd(title string, at image.Point, items []popupItem) {
	l := &listBox{hint: "Search", none: "Nothing by that name"}
	for _, it := range items {
		l.items = append(l.items, listItem{icon: it.icon, label: it.label, note: e.keyText(it.key), words: addWords[it.label], off: it.off, do: func() {
			it.do()
			e.remember()
		}})
	}
	e.showBody(title, at, l)
}

// addCorner is where the menu opens without a pointer: beside its button.
func (e *studio) addCorner() image.Point {
	dock, _, _ := e.docks(e.size)
	return image.Pt(dock.Max.X-24, dock.Max.Y-90)
}

// addByKey opens it for a shortcut, whose letter is not part of the search.
func (e *studio) addByKey() {
	e.addMenu(e.addCorner())
	if e.menu == nil {
		return
	}
	if l, ok := e.menu.body.(*listBox); ok {
		l.mute = true
	}
}
