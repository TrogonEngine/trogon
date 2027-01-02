package studio

// tipWidest is the widest button that counts as an icon without a label.
const tipWidest = 44

func isIcon(b button) bool {
	return b.name != "" && b.bounds.Dx() <= tipWidest && b.role != "listitem" && b.role != "switch"
}

// buttonTip is the button's own tip. An icon without one says its name and
// its shortcut.
func (e *studio) buttonTip(b button) tipArea {
	if b.tip != "" || !isIcon(b) {
		return tipArea{r: b.bounds, text: b.tip, raw: b.raw}
	}
	keys := b.shortcut
	switch {
	case b.key == keyPlay:
		keys = functionKey(e.options().PlayKey)
	case keys == "" && b.key != 0 && keyNames[b.key] != "":
		keys = e.keyText(chord{key: b.key, ctrl: b.ctrl}.String())
	}
	return tipArea{r: b.bounds, text: b.name, keys: keys}
}
