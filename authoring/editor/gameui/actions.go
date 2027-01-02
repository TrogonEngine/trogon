package gameui

import (
	"path"
	"regexp"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// Actions that a button can name and that every game made with this package
// knows. "open.settings" opens settings.screen, which is beside the screen,
// and "scene.level1" starts level1.scene.
const (
	ActionBack   = "back"        // closes the screen
	ActionPlay   = "game.play"   // starts the first scene of the game
	ActionResume = "game.resume" // closes all screens
	ActionQuit   = "game.quit"
	OpenPrefix   = "open."
	ScenePrefix  = "scene."
)

var (
	actionName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)*$`)
	notWord    = regexp.MustCompile(`[^a-zA-Z0-9_]+`)
)

// IsAction reports whether a file can name an action like that.
func IsAction(name string) bool { return actionName.MatchString(name) }

// OpenAction is the action that opens a screen. It is false for a file whose
// name a screen cannot write.
func OpenAction(file string) (string, bool) {
	a := OpenPrefix + strings.TrimSuffix(path.Base(file), screen.Ext)
	return a, IsAction(a)
}

// SceneActions names the action that starts each scene. Signs that an action
// cannot have become "_", and scenes of the same name get their folder too.
func SceneActions(scenes []string) map[string]string {
	word := func(s string) string {
		s = notWord.ReplaceAllString(strings.TrimSuffix(s, path.Ext(s)), "_")
		if s == "" || s[0] >= '0' && s[0] <= '9' {
			s = "_" + s
		}
		return ScenePrefix + s
	}
	short := map[string]int{}
	for _, f := range scenes {
		short[word(path.Base(f))]++
	}
	out := make(map[string]string, len(scenes))
	for _, f := range scenes {
		a := word(path.Base(f))
		if short[a] > 1 {
			a = word(f)
		}
		out[a] = f
	}
	return out
}
