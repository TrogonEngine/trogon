package studio

import (
	"errors"
	"image"
)

// addWords are other names that people type to find an object.
var addWords = map[string]string{
	"Cube": "box block", "Sphere": "ball", "Floor": "plane ground", "Point light": "lamp bulb", "Spot light": "lamp torch", "Sun": "light directional day",
	"Camera": "view", "Empty": "marker group null", "Terrain": "ground land hills", "Tile": "wall floor block", "Goal": "flag end", "Player": "person start",
}

const addTitle = "Add to the scene"

// addedAgain lets Repeat add the same kind of object once more.
func (e *studio) addedAgain(label string) {
	e.repeatable("Add "+label, func() {
		for _, it := range e.addItems(nil) {
			if it.label == label && !it.off {
				it.do()
				return
			}
		}
		e.fail(errors.New("there can be only one of it"))
	})
}

// showAdd opens the list of new objects. Typing searches it.
func (e *studio) showAdd(title string, at image.Point, items []popupItem) {
	l := &listBox{hint: "Search", none: "Nothing by that name"}
	for _, it := range items {
		l.items = append(l.items, listItem{icon: it.icon, label: it.label, note: e.keyText(it.key), words: addWords[it.label], off: it.off, carry: title == addTitle, do: func() {
			it.do()
			e.addedAgain(it.label)
			e.remember()
		}})
	}
	e.showBody(title, at, l)
}

// addCorner is where the menu opens without a pointer: beside its button.
func (e *studio) addCorner() image.Point {
	dock, _, _ := e.docks(e.size)
	return image.Pt(dock.Max.X-24, dock.Min.Y+headH+findH)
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
