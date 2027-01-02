package steam

import (
	"time"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// Event is something Steam reports. It is one of the types in this file.
type Event interface{ event() }

type (
	// OverlayChanged reports the overlay opening over the game or closing.
	// A game for one player pauses meanwhile.
	OverlayChanged struct{ Active bool }
	// QuitRequested reports that the Steam client ends. The game should save
	// and end too.
	QuitRequested struct{}
	// Resumed reports that the computer woke up.
	Resumed struct{}
	// ConnectionChanged reports the connection to Steam's servers.
	ConnectionChanged struct {
		Connected bool
		Err       error // why not
	}
	// LaunchChanged reports that the player followed a link into the running
	// game. [Client.LaunchCommand] has it.
	LaunchChanged struct{}

	// FriendChanged reports a new name, state or picture of a friend or of
	// another player in the same lobby.
	FriendChanged struct{ Friend ID }
	// LobbyJoinRequested reports that the player accepted an invitation, or
	// chose to join a friend in Steam. Join the lobby.
	LobbyJoinRequested struct{ Lobby, Friend ID }
	// JoinRequested is the same for a friend whose rich presence has
	// "connect". Connect is its text. It comes from another player's
	// computer, so check it.
	JoinRequested struct {
		Friend  ID
		Connect string
	}
	// LobbyInvited reports an invitation that is not answered yet. Steam
	// shows it too.
	LobbyInvited struct{ Lobby, Friend ID }
	// LobbyChanged reports new data of a lobby, or of Member if that is not
	// the lobby itself.
	LobbyChanged struct{ Lobby, Member ID }
	// LobbyMemberChanged reports a player who came or left. By is the one who
	// did it, another player for a kick.
	LobbyMemberChanged struct {
		Lobby, Member, By ID
		Joined            bool
	}
	// LobbyMessage is a message to all in a lobby, also one's own.
	LobbyMessage struct {
		Lobby, From ID
		Data        []byte
	}
	// LobbyLost reports that this player was removed from a lobby or lost the
	// connection to it.
	LobbyLost struct{ Lobby ID }
	// PeerLost reports that messages to a player do not arrive any more.
	PeerLost struct{ Peer ID }

	// DLCInstalled reports a DLC that can be used from now on.
	DLCInstalled struct{ App AppID }
	// ItemInstalled reports a Workshop item that arrived or was updated.
	ItemInstalled struct{ Item ItemID }
	// ItemDownloaded reports the end of a download that
	// [Client.DownloadItem] started.
	ItemDownloaded struct {
		Item ItemID
		Err  error
	}
	// ScreenshotRequested reports that the player pressed Steam's key for
	// screenshots while [Client.HookScreenshots] is on. Answer with
	// [Client.AddScreenshot].
	ScreenshotRequested struct{}
	// ScreenshotSaved reports the end of [Client.AddScreenshot].
	ScreenshotSaved struct{ Err error }
	// TextEntered is the end of [Client.EnterText]. OK is false if the player
	// cancelled.
	TextEntered struct {
		Text string
		OK   bool
	}
	// KeyboardClosed reports that the floating keyboard is gone.
	KeyboardClosed struct{}

	// PlayerChecked is Steam's answer to [Session.CheckTicket]. It can come
	// again later, for example when the player's ticket was cancelled. Remove
	// a player with an Err.
	PlayerChecked struct {
		Player ID
		Owner  ID // another one if the game is borrowed
		Err    error
	}
)

func (OverlayChanged) event()      {}
func (QuitRequested) event()       {}
func (Resumed) event()             {}
func (ConnectionChanged) event()   {}
func (LaunchChanged) event()       {}
func (FriendChanged) event()       {}
func (LobbyJoinRequested) event()  {}
func (JoinRequested) event()       {}
func (LobbyInvited) event()        {}
func (LobbyChanged) event()        {}
func (LobbyMemberChanged) event()  {}
func (LobbyMessage) event()        {}
func (LobbyLost) event()           {}
func (PeerLost) event()            {}
func (DLCInstalled) event()        {}
func (ItemInstalled) event()       {}
func (ItemDownloaded) event()      {}
func (ScreenshotRequested) event() {}
func (ScreenshotSaved) event()     {}
func (TextEntered) event()         {}
func (KeyboardClosed) event()      {}
func (PlayerChecked) event()       {}

// maxEvents is how many events wait for a game that does not call Next. The
// oldest go first.
const maxEvents = 1024

// Next returns the next event since the last calls. Call it each frame until
// there is none.
func (s *Session) Next() (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == 0 {
		return nil, false
	}
	e := s.events[0]
	s.events = s.events[1:]
	return e, true
}

func (s *Session) emit(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == maxEvents {
		s.events = s.events[1:]
	}
	s.events = append(s.events, e)
}

// on decodes a callback and queues the event that f makes of it. A nil event
// is none.
func on[T any](s *Session, data []byte, f func(T) Event) {
	v, err := steamlib.Decode[T](data)
	if err != nil {
		return // an SDK that has changed the struct
	}
	if e := f(v); e != nil {
		s.emit(e)
	}
}

// event turns a callback into an event. It runs on the thread.
func (s *Session) event(id int32, data []byte) {
	switch id {
	case steamlib.IDOverlay:
		on(s, data, func(v steamlib.Overlay) Event { return OverlayChanged{v.Active != 0} })
	case steamlib.IDShutdown:
		s.emit(QuitRequested{})
	case steamlib.IDResume:
		s.emit(Resumed{})
	case steamlib.IDServersConnected:
		s.emit(ConnectionChanged{Connected: true})
	case steamlib.IDServersDisconnected:
		on(s, data, func(v steamlib.ServersDisconnected) Event { return ConnectionChanged{Err: result(v.Result)} })
	case steamlib.IDConnectFailure:
		on(s, data, func(v steamlib.ConnectFailure) Event { return ConnectionChanged{Err: result(v.Result)} })
	case steamlib.IDLaunchURL:
		s.emit(LaunchChanged{})
	case steamlib.IDPersonaChange:
		on(s, data, func(v steamlib.PersonaChange) Event { return FriendChanged{ID(v.User)} })
	case steamlib.IDLobbyJoinRequest:
		on(s, data, func(v steamlib.LobbyJoinRequest) Event { return LobbyJoinRequested{ID(v.Lobby), ID(v.Friend)} })
	case steamlib.IDPresenceJoin:
		on(s, data, func(v steamlib.PresenceJoin) Event {
			return JoinRequested{ID(v.Friend), steamlib.Text(v.Connect[:])}
		})
	case steamlib.IDLobbyInvite:
		on(s, data, func(v steamlib.LobbyInvite) Event { return LobbyInvited{ID(v.Lobby), ID(v.User)} })
	case steamlib.IDLobbyData:
		on(s, data, func(v steamlib.LobbyData) Event {
			if v.Success == 0 {
				return nil
			}
			return LobbyChanged{ID(v.Lobby), ID(v.Member)}
		})
	case steamlib.IDLobbyMember:
		on(s, data, func(v steamlib.LobbyMember) Event {
			return LobbyMemberChanged{ID(v.Lobby), ID(v.User), ID(v.By), v.Change&1 != 0}
		})
	case steamlib.IDLobbyChat:
		on(s, data, s.lobbyMessage)
	case steamlib.IDLobbyKicked:
		on(s, data, func(v steamlib.LobbyKicked) Event { return LobbyLost{ID(v.Lobby)} })
	case steamlib.IDDLCInstalled:
		on(s, data, func(v steamlib.DLCInstalled) Event { return DLCInstalled{AppID(v.App)} })
	case steamlib.IDItemInstalled:
		on(s, data, func(v steamlib.ItemInstalled) Event { return ItemInstalled{ItemID(v.Item)} })
	case steamlib.IDItemDownloaded:
		on(s, data, func(v steamlib.ItemDownloaded) Event { return ItemDownloaded{ItemID(v.Item), result(v.Result)} })
	case steamlib.IDScreenshotRequest:
		s.emit(ScreenshotRequested{})
	case steamlib.IDScreenshotReady:
		on(s, data, func(v steamlib.ScreenshotReady) Event { return ScreenshotSaved{result(v.Result)} })
	case steamlib.IDTextInput:
		on(s, data, s.textEntered)
	case steamlib.IDKeyboardClosed:
		s.emit(KeyboardClosed{})
	case steamlib.IDAuthSession:
		on(s, data, func(v steamlib.AuthSession) Event {
			var err error
			if v.Result != 0 {
				err = TicketError(v.Result)
			}
			return PlayerChecked{ID(v.User), ID(v.Owner), err}
		})
	case steamlib.IDSessionRequest:
		s.sessionRequest(ID(steamlib.IdentityID(data)))
	case steamlib.IDSessionFailed:
		if peer := ID(steamlib.IdentityID(data)); peer != 0 {
			s.emit(PeerLost{peer})
		}
	}
}

func unixTime(t uint32) time.Time {
	if t == 0 {
		return time.Time{}
	}
	return time.Unix(int64(t), 0).UTC()
}
