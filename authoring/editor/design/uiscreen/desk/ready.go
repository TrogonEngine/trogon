package desk

import (
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

const readyGroup = "Ready-made menus"

// readyMenu is a menu made of normal widgets. The styles are names of the
// look, and so it takes on the look of the game.
type readyMenu struct{ name, doc, text string }

var readyMenus = []readyMenu{
	{"Main menu", "A title with Play, Settings and Quit. Change the texts and actions as you like.", `// Main menu. Change the actions to those of your game.
Column {
    id: main_menu
    anchor: center
    width: 360
    style: panel
    gap: 12
    align: stretch

    Text { text: "My Game"; style: display; align: center }
    Button { id: play; text: "Play"; action: game.play; size: large }
    Button { id: settings; text: "Settings"; action: open.settings; variant: tonal }
    Button { id: quit; text: "Quit"; action: game.quit; variant: tonal }
}
`},
	{"Pause menu", "Resume, Settings and Main menu, for when the game is paused.", `// Pause menu. Change the actions to those of your game.
Column {
    id: pause_menu
    anchor: center
    width: 320
    style: panel
    gap: 12
    align: stretch

    Text { text: "Paused"; style: heading; align: center }
    Button { id: resume; text: "Resume"; action: game.resume }
    Button { id: settings; text: "Settings"; action: open.settings; variant: tonal }
    Button { id: leave; text: "Main menu"; action: open.mainMenu; variant: tonal }
}
`},
	{"Settings menu", "Sound sliders, options and a quality choice.", `// Settings. Put the names of your game's values in place of the numbers.
Column {
    id: settings_menu
    anchor: center
    width: 360
    style: panel
    gap: 16
    align: stretch

    Text { text: "Settings"; style: heading }
    Row {
        gap: 12
        align: center
        Text { text: "Music"; width: 90 }
        Slider { id: music; value: 0.7; width: fill }
    }
    Row {
        gap: 12
        align: center
        Text { text: "Sounds"; width: 90 }
        Slider { id: sounds; value: 0.8; width: fill }
    }
    Row {
        gap: 12
        align: center
        Text { text: "Quality"; width: 90 }
        Dropdown { id: quality; items: ["Low", "Medium", "High"]; selected: 1; width: fill }
    }
    Checkbox { id: fullscreen; text: "Full screen"; checked: true }
    Checkbox { id: captions; text: "Show captions"; checked: false }
    Button { id: back; text: "Back"; action: back }
}
`},
	{"Inventory", "A grid of items with a Use button.", `// Inventory. Bind items to a list of your game, such as {bag.names}.
Column {
    id: inventory
    anchor: center
    width: 360
    style: panel
    gap: 12
    align: stretch

    Row {
        align: center
        Text { text: "Inventory"; style: title; width: fill }
        Text { text: "3 of 12"; style: small }
    }
    GridView {
        id: items
        height: 190
        cellWidth: 96
        cellHeight: 52
        items: ["Potion", "Rope", "Map"]
        selected: 0
    }
    Row {
        gap: 8
        justify: end
        Button { id: drop; text: "Drop"; action: inventory.drop; variant: tonal }
        Button { id: use; text: "Use"; action: inventory.use }
    }
}
`},
}

// parsed reads what an item of the Add list adds. Comments above the widget
// come along.
func parsed(text string) (*screen.Node, []string, error) {
	f, err := screen.Parse("", text)
	if err != nil {
		return nil, nil, err
	}
	return f.Root, f.Before, nil
}

// comment puts lines above a widget that has just been added.
func comment(parent, n *screen.Node, lines []string) {
	for _, it := range parent.Items {
		if it.Child == n && len(lines) > 0 {
			it.Before = append([]string{""}, lines...)
		}
	}
}
