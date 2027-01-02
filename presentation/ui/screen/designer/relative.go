package designer

import (
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"slices"
)

var linkNames = []string{"xTarget", "yTarget", "xAlign", "yAlign"}

func freeContainer(name string) bool { return name == typeStack || name == "Relative" }

func linkProp(name string) bool {
	return slices.Contains(linkNames, name)
}

func clearLinks(n *screen.Node) {
	for _, name := range linkNames {
		n.Unset(name)
	}
}

// Offer only named siblings. A target cannot point to the widget itself.
func (e *Editor) linkProps(n *screen.Node) []screen.Prop {
	parent, _ := e.file.Parent(n)
	if parent == nil || parent.Type != "Relative" {
		return nil
	}
	names := []string{}
	for _, kid := range parent.Kids() {
		if id := e.PropertyValue(kid, "id").Text; kid != n && id != "" {
			names = append(names, id)
		}
	}
	var result []screen.Prop
	for _, p := range screen.Common() {
		if !linkProp(p.Name) {
			continue
		}
		if p.Kind == screen.KindID {
			p.Kind, p.Choices = screen.KindChoice, names
		}
		result = append(result, p)
	}
	return result
}
