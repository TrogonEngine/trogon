package steam

import (
	"image"
	"os"
	"strings"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// ID returns the player's ID, also without a connection, or 0 without Steam.
func (c *Client) ID() ID { return get(c.Session, c.id) }

func (c *Client) id() ID { return ID(c.lib.Call("User.GetSteamID").Uint64()) }

// Connected reports whether there is a connection to Steam's servers.
func (c *Client) Connected() bool { return c.is("User.BLoggedOn") }

// is runs a question without Steam's answer being an error.
func (s *Session) is(name string, args ...any) bool {
	return get(s, func() bool { return s.lib.Call(name, args...).Bool() })
}

func (s *Session) text(name string, args ...any) string {
	return get(s, func() string { return s.lib.Call(name, args...).Text() })
}

// Owned reports whether the player may play the game. Without Steam it is
// false.
func (c *Client) Owned() bool { return c.is("Apps.BIsSubscribed") }

// Borrowed reports whether the game belongs to another member of the player's
// family.
func (c *Client) Borrowed() bool { return c.is("Apps.BIsSubscribedFromFamilySharing") }

// Owner returns who bought the game.
func (c *Client) Owner() ID {
	return get(c.Session, func() ID { return ID(c.lib.Call("Apps.GetAppOwner").Uint64()) })
}

// Language returns the language the player chose for the game, in Steam's
// names, such as "brazilian".
func (c *Client) Language() string { return c.text("Apps.GetCurrentGameLanguage") }

// Branch returns the beta branch that is installed, or "".
func (c *Client) Branch() string {
	return get(c.Session, func() string {
		name := make([]byte, 256)
		if !c.lib.Call("Apps.GetCurrentBetaName", name, len(name)).Bool() {
			return ""
		}
		return steamlib.Text(name)
	})
}

// LaunchCommand returns the arguments of a steam://run link or an accepted
// invitation. They come from others, so check them. The setting "Use launch
// command line" of the app must be on, otherwise they are in [os.Args].
func (c *Client) LaunchCommand() string {
	return get(c.Session, func() string {
		line := make([]byte, 1024)
		c.lib.Call("Apps.GetLaunchCommandLine", line, len(line))
		return steamlib.Text(line)
	})
}

// LaunchLobby returns the lobby of an invitation that started the game.
func (c *Client) LaunchLobby() (ID, bool) {
	for _, args := range [][]string{os.Args, strings.Fields(c.LaunchCommand())} {
		for i, a := range args[:max(len(args)-1, 0)] {
			if a == "+connect_lobby" {
				id, err := ParseID(args[i+1])
				return id, err == nil
			}
		}
	}
	return 0, false
}

// DLC is an extra of the game in the store.
type DLC struct {
	App       AppID
	Name      string
	Available bool // in the store
	Installed bool // and owned
}

// DLC lists the extras of the game.
func (c *Client) DLC() []DLC {
	return get(c.Session, func() []DLC {
		var list []DLC
		for i := range c.lib.Call("Apps.GetDLCCount").Int() {
			var app uint32
			var available bool
			name := make([]byte, 256)
			if c.lib.Call("Apps.BGetDLCDataByIndex", i, &app, &available, name, len(name)).Bool() {
				list = append(list, DLC{AppID(app), steamlib.Text(name), available, c.lib.Call("Apps.BIsDlcInstalled", app).Bool()})
			}
		}
		return list
	})
}

// HasDLC reports whether the player owns a DLC and it is installed.
func (c *Client) HasDLC(app AppID) bool { return c.is("Apps.BIsDlcInstalled", uint32(app)) }

// InstallDLC starts the download of a DLC that the player owns.
// [DLCInstalled] reports the end.
func (c *Client) InstallDLC(app AppID) error { return c.tell("Apps.InstallDLC", uint32(app)) }

// UninstallDLC removes a DLC from the computer.
func (c *Client) UninstallDLC(app AppID) error { return c.tell("Apps.UninstallDLC", uint32(app)) }

// DLCProgress returns the bytes of a DLC that have arrived. ok is false if it
// is not being downloaded.
func (c *Client) DLCProgress(app AppID) (done, total uint64, ok bool) {
	_ = c.do(func() { ok = c.lib.Call("Apps.GetDlcDownloadProgress", uint32(app), &done, &total).Bool() })
	return done, total, ok
}

// OnSteamDeck reports whether the game runs on a Steam Deck.
func (c *Client) OnSteamDeck() bool { return c.is("Utils.IsSteamRunningOnSteamDeck") }

// BigPicture reports whether Steam is in the mode for a television and a
// controller, as it always is on a Steam Deck in game mode.
func (c *Client) BigPicture() bool { return c.is("Utils.IsSteamInBigPictureMode") }

// Keyboard is a kind of on-screen keyboard.
type Keyboard int32

// The keyboards.
const (
	KeyboardLine Keyboard = iota // Enter closes it
	KeyboardText                 // several lines
	KeyboardMail
	KeyboardNumber
)

// ShowKeyboard opens Steam's keyboard over the game, for a player without a
// real one. It types into the window like a real one. field is the text field
// in pixels of the window, which stays visible. It fails with [ErrRefused]
// where Steam has no such keyboard.
func (c *Client) ShowKeyboard(kind Keyboard, field image.Rectangle) error {
	return c.ask("Utils.ShowFloatingGamepadTextInput", int(kind), field.Min.X, field.Min.Y, field.Dx(), field.Dy())
}

// HideKeyboard closes the keyboard.
func (c *Client) HideKeyboard() error { return c.ask("Utils.DismissFloatingGamepadTextInput") }

// TextEntry describes a full-screen text entry.
type TextEntry struct {
	Title    string
	Text     string // to start with
	Max      int    // characters
	Lines    bool   // several lines
	Password bool   // show dots
}

// EnterText opens Steam's full-screen text entry, which needs Big Picture.
// [TextEntered] has the answer.
func (c *Client) EnterText(e TextEntry) error {
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	return c.ask("Utils.ShowGamepadTextInput", flag(e.Password), flag(e.Lines), e.Title, uint32(max(e.Max, 0)), e.Text)
}

func (s *Session) textEntered(v steamlib.TextInput) Event {
	if !v.Submitted {
		return TextEntered{}
	}
	// Outside the callback the text is gone.
	text := make([]byte, max(s.lib.Call("Utils.GetEnteredGamepadTextLength").Uint32(), 1))
	if !s.lib.Call("Utils.GetEnteredGamepadTextInput", text, uint32(len(text))).Bool() {
		return TextEntered{}
	}
	return TextEntered{steamlib.Text(text), true}
}

// AddScreenshot puts a picture into the player's screenshots.
// [ScreenshotSaved] reports the end.
func (c *Client) AddScreenshot(img image.Image) error {
	b := img.Bounds()
	rgb := make([]byte, 0, 3*b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			rgb = append(rgb, byte(r>>8), byte(g>>8), byte(bl>>8))
		}
	}
	shot := uint32(0)
	if err := c.do(func() {
		shot = c.lib.Call("Screenshots.WriteScreenshot", rgb, uint32(len(rgb)), b.Dx(), b.Dy()).Uint32()
	}); err != nil {
		return err
	}
	if shot == 0 {
		return ErrRefused
	}
	return nil
}

// TakeScreenshot lets the overlay take a picture, as the player's key does.
func (c *Client) TakeScreenshot() error { return c.tell("Screenshots.TriggerScreenshot") }

// HookScreenshots makes the player's key send [ScreenshotRequested] instead of
// letting the overlay take the picture. It is needed where the overlay does
// not work.
func (c *Client) HookScreenshots(on bool) error { return c.tell("Screenshots.HookScreenshots", on) }
