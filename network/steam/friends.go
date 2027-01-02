package steam

import (
	"fmt"
	"image"
	"strconv"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// ParseID reads an ID in decimal.
func ParseID(s string) (ID, error) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("steam: %q is no Steam ID", s)
	}
	return ID(n), nil
}

// FriendState is what a friend is doing.
type FriendState int32

// The states.
const (
	StateOffline FriendState = iota
	StateOnline
	StateBusy
	StateAway
	StateSnooze
	StateTrading // looking to trade
	StatePlaying // looking to play
	StateInvisible
)

// Friend is a friend of the player.
type Friend struct {
	ID    ID
	Name  string
	State FriendState
	Game  AppID // being played, or 0
	Lobby ID    // that can be joined, or 0
}

const friendsOnly = 4 // k_EFriendFlagImmediate

// Friends lists the player's friends.
func (c *Client) Friends() []Friend {
	return get(c.Session, func() []Friend {
		var list []Friend
		for i := range c.lib.Call("Friends.GetFriendCount", friendsOnly).Int() {
			id := c.lib.Call("Friends.GetFriendByIndex", i, friendsOnly).Uint64()
			f := Friend{
				ID:    ID(id),
				Name:  c.lib.Call("Friends.GetFriendPersonaName", id).Text(),
				State: FriendState(c.lib.Call("Friends.GetFriendPersonaState", id).Int()),
			}
			info := make([]byte, steamlib.Size[steamlib.FriendGame]())
			if c.lib.Call("Friends.GetFriendGamePlayed", id, info).Bool() {
				if g, err := steamlib.Decode[steamlib.FriendGame](info); err == nil {
					// The lowest 24 bits of a game ID are the app.
					f.Game, f.Lobby = AppID(g.Game&0xffffff), ID(g.Lobby)
				}
			}
			list = append(list, f)
		}
		return list
	})
}

// Name returns the player's name in Steam. It can contain any characters.
func (c *Client) Name() string { return c.text("Friends.GetPersonaName") }

// NameOf returns the name of a friend or of a player in the same lobby. For
// others it is "" or "[unknown]".
func (c *Client) NameOf(id ID) string { return c.text("Friends.GetFriendPersonaName", uint64(id)) }

// Picture returns the picture of a player, 64 pixels wide, or nil if it is
// not loaded. [FriendChanged] comes once it is.
func (c *Client) Picture(id ID) *image.NRGBA {
	return get(c.Session, func() *image.NRGBA {
		handle := c.lib.Call("Friends.GetMediumFriendAvatar", uint64(id)).Int()
		var w, h uint32
		if handle <= 0 || !c.lib.Call("Utils.GetImageSize", handle, &w, &h).Bool() || w == 0 || h == 0 || w > 1024 || h > 1024 {
			return nil
		}
		img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
		if !c.lib.Call("Utils.GetImageRGBA", handle, img.Pix, len(img.Pix)).Bool() {
			return nil
		}
		return img
	})
}

// SetPresence sets a text that friends can see. An empty value removes it.
// The key "steam_display" names a text from the app's settings, "status" is
// shown in the friend's details, and "connect" lets friends join: they get its
// value as [JoinRequested] or on the command line.
func (c *Client) SetPresence(key, value string) error {
	return c.ask("Friends.SetRichPresence", key, value)
}

// ClearPresence removes all texts that friends can see.
func (c *Client) ClearPresence() error { return c.tell("Friends.ClearRichPresence") }

// PresenceOf returns a text that a friend's game has set.
func (c *Client) PresenceOf(friend ID, key string) string {
	return c.text("Friends.GetFriendRichPresence", uint64(friend), key)
}

// Invite invites a friend with a connect text, for a game without lobbies.
func (c *Client) Invite(friend ID, connect string) error {
	return c.ask("Friends.InviteUserToGame", uint64(friend), connect)
}

// PlayedWith adds somebody to the list of players met lately.
func (c *Client) PlayedWith(player ID) error { return c.tell("Friends.SetPlayedWith", uint64(player)) }

// OverlayEnabled reports whether the overlay can be opened. It takes a few
// seconds after the start, and players can switch it off.
func (c *Client) OverlayEnabled() bool { return c.is("Utils.IsOverlayEnabled") }

// Corner is where the overlay shows its messages.
type Corner int32

// The corners.
const (
	TopLeft Corner = iota
	TopRight
	BottomLeft
	BottomRight
)

// SetOverlayCorner moves the messages of the overlay.
func (c *Client) SetOverlayCorner(corner Corner) error {
	return c.tell("Utils.SetOverlayNotificationPosition", int(corner))
}

// OpenOverlay opens a page of the overlay: "friends", "community", "players",
// "settings", "stats" or "achievements".
func (c *Client) OpenOverlay(page string) error {
	return c.overlay("Friends.ActivateGameOverlay", page)
}

// OpenProfile opens a player's profile in the overlay.
func (c *Client) OpenProfile(player ID) error {
	return c.overlay("Friends.ActivateGameOverlayToUser", "steamid", uint64(player))
}

// OpenPage opens a web address, with https://, in the overlay.
func (c *Client) OpenPage(url string) error {
	return c.overlay("Friends.ActivateGameOverlayToWebPage", url, 0)
}

// OpenStore opens the store page of a game or DLC in the overlay.
func (c *Client) OpenStore(app AppID) error {
	return c.overlay("Friends.ActivateGameOverlayToStore", uint32(app), 0)
}

// OpenInvite opens the list of friends to invite to a lobby.
func (c *Client) OpenInvite(lobby ID) error {
	return c.overlay("Friends.ActivateGameOverlayInviteDialog", uint64(lobby))
}

// overlay opens the overlay, or fails with [ErrRefused] if it is off, which
// Steam does not report by itself.
func (c *Client) overlay(name string, args ...any) error {
	enabled := false
	if err := c.do(func() {
		if enabled = c.lib.Call("Utils.IsOverlayEnabled").Bool(); enabled {
			c.lib.Call(name, args...)
		}
	}); err != nil {
		return err
	}
	if !enabled {
		return fmt.Errorf("%w: the overlay is off", ErrRefused)
	}
	return nil
}
