package gameui

import (
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

type menuState struct{ name, focus string }

func (u *UI) rememberMenu() {
	top := u.Top()
	if top == "" {
		u.menus = nil
		return
	}
	if i := slices.IndexFunc(u.menus, func(m menuState) bool { return m.name == top }); i >= 0 {
		u.menus = u.menus[:i]
	}
	u.menus = append(u.menus, menuState{top, u.Focused()})
}

func (u *UI) Step(dt time.Duration) {
	u.rememberMenu()
	u.UI.Step(dt)
	u.rememberMenu()
}

// Checkpoint saves navigation and HUD preferences without persisting text
// input or replaying buttons that could start a scene or exit the game.
func (u *UI) Checkpoint() func() error {
	if u == nil {
		return func() error { return nil }
	}
	u.rememberMenu()
	menus, hud, style, glass := slices.Clone(u.menus), u.HUD(), u.Style(), u.Glass()
	return func() error {
		u.CloseAll()
		u.Input(core.InputEvent{Kind: core.InputReset})
		if u.Style() != style {
			if err := u.SetStyle(style); err != nil {
				return err
			}
		}
		if err := u.SetGlass(glass); err != nil {
			return err
		}
		if err := u.SetHUD(hud); err != nil {
			return err
		}
		for _, m := range menus {
			if err := u.Open(m.name); err != nil {
				return err
			}
			if m.focus != "" {
				u.Focus(m.focus)
			}
		}
		u.menus = slices.Clone(menus)
		return nil
	}
}
