package steam

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// LobbyKind says who can find and join a lobby.
type LobbyKind int32

// The kinds.
const (
	LobbyPrivate   LobbyKind = iota // by invitation
	LobbyFriends                    // friends of a member, too
	LobbyPublic                     // everybody
	LobbyInvisible                  // found by a search, but not by friends
)

// LobbyError is why a lobby could not be joined, an EChatRoomEnterResponse.
type LobbyError uint32

// Reasons a game may want to explain.
const (
	LobbyGone       LobbyError = 2
	LobbyNotAllowed LobbyError = 3
	LobbyFull       LobbyError = 4
)

// Error implements error.
func (e LobbyError) Error() string {
	text := map[LobbyError]string{
		LobbyGone: "the lobby does not exist", LobbyNotAllowed: "not allowed", LobbyFull: "the lobby is full",
		6: "banned", 7: "the account is limited", 10: "a member has blocked the player",
		11: "the player has blocked a member", 15: "too many attempts",
	}[e]
	if text == "" {
		text = "failed"
	}
	return fmt.Sprintf("steam: join lobby: %s (%d)", text, uint32(e))
}

// CreateLobby opens a lobby for up to members players, 250 at most. The player
// is in it and owns it. If ctx ends first, the player leaves a lobby that Steam
// makes all the same.
func (c *Client) CreateLobby(ctx context.Context, kind LobbyKind, members int) (ID, error) {
	made, err := callLate(ctx, c.Session, func() uint64 {
		return c.lib.Call("Matchmaking.CreateLobby", int(kind), members).Uint64()
	}, nil, func(late steamlib.LobbyCreated) {
		if Result(late.Result) == resultOK {
			c.lib.Call("Matchmaking.LeaveLobby", late.Lobby)
		}
	})
	if err == nil {
		err = result(made.Result)
	}
	return ID(made.Lobby), err
}

// JoinLobby enters a lobby. It fails with a [LobbyError] if that is not
// possible. If ctx ends first the player may still get in, so leave then.
func (c *Client) JoinLobby(ctx context.Context, lobby ID) error {
	entered, err := call[steamlib.LobbyEnter](ctx, c.Session, func() uint64 {
		return c.lib.Call("Matchmaking.JoinLobby", uint64(lobby)).Uint64()
	}, nil)
	if err == nil && entered.Response != 1 {
		err = LobbyError(entered.Response)
	}
	return err
}

// LeaveLobby leaves a lobby. The others get [LobbyMemberChanged]. If the owner
// leaves, Steam makes another member the owner.
func (c *Client) LeaveLobby(lobby ID) error {
	return c.tell("Matchmaking.LeaveLobby", uint64(lobby))
}

// Distance is how far away a found lobby may be.
type Distance int32

// The distances.
const (
	Close Distance = iota
	Region
	Far
	Worldwide
)

// Compare is how a number of a lobby is compared.
type Compare int32

// The comparisons.
const (
	AtMost    Compare = -2
	Below     Compare = -1
	Equal     Compare = 0
	Above     Compare = 1
	AtLeast   Compare = 2
	Different Compare = 3
)

// LobbyNumber asks for lobbies whose data under Key is a number that compares
// to Value.
type LobbyNumber struct {
	Key     string
	Compare Compare
	Value   int32
}

// LobbySearch says which lobbies to find. Full ones are never found.
type LobbySearch struct {
	Data    map[string]string // the lobby's data has these values
	Numbers []LobbyNumber
	Slots   int // at least so many free places
	Within  Distance
	Max     int // zero means Steam's limit of 50
}

// FindLobbies searches public and invisible lobbies, the nearest first. Their
// data can be read without joining.
func (c *Client) FindLobbies(ctx context.Context, search LobbySearch) ([]ID, error) {
	var list []ID
	_, err := call(ctx, c.Session, func() uint64 {
		for key, value := range search.Data {
			c.lib.Call("Matchmaking.AddRequestLobbyListStringFilter", key, value, int(Equal))
		}
		for _, n := range search.Numbers {
			c.lib.Call("Matchmaking.AddRequestLobbyListNumericalFilter", n.Key, n.Value, int(n.Compare))
		}
		if search.Slots > 0 {
			c.lib.Call("Matchmaking.AddRequestLobbyListFilterSlotsAvailable", search.Slots)
		}
		if search.Max > 0 {
			c.lib.Call("Matchmaking.AddRequestLobbyListResultCountFilter", search.Max)
		}
		c.lib.Call("Matchmaking.AddRequestLobbyListDistanceFilter", int(search.Within))
		return c.lib.Call("Matchmaking.RequestLobbyList").Uint64()
	}, func(v steamlib.LobbyList) error {
		for i := range int(v.Count) {
			list = append(list, ID(c.lib.Call("Matchmaking.GetLobbyByIndex", i).Uint64()))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// LobbyMembers lists the players in a lobby that this player is in.
func (c *Client) LobbyMembers(lobby ID) []ID {
	return get(c.Session, func() []ID {
		var list []ID
		for i := range c.lib.Call("Matchmaking.GetNumLobbyMembers", uint64(lobby)).Int() {
			list = append(list, ID(c.lib.Call("Matchmaking.GetLobbyMemberByIndex", uint64(lobby), i).Uint64()))
		}
		return list
	})
}

// LobbyOwner returns the owner of a lobby that this player is in.
func (c *Client) LobbyOwner(lobby ID) ID {
	return get(c.Session, func() ID { return ID(c.lib.Call("Matchmaking.GetLobbyOwner", uint64(lobby)).Uint64()) })
}

// SetLobbyOwner gives the lobby to another member.
func (c *Client) SetLobbyOwner(lobby, member ID) error {
	return c.ask("Matchmaking.SetLobbyOwner", uint64(lobby), uint64(member))
}

// LobbyLimit returns how many players fit into a lobby.
func (c *Client) LobbyLimit(lobby ID) int {
	return get(c.Session, func() int { return c.lib.Call("Matchmaking.GetLobbyMemberLimit", uint64(lobby)).Int() })
}

// SetLobbyLimit changes how many players fit into the player's own lobby.
func (c *Client) SetLobbyLimit(lobby ID, members int) error {
	return c.ask("Matchmaking.SetLobbyMemberLimit", uint64(lobby), members)
}

// SetLobbyKind changes who can find and join the player's own lobby.
func (c *Client) SetLobbyKind(lobby ID, kind LobbyKind) error {
	return c.ask("Matchmaking.SetLobbyType", uint64(lobby), int(kind))
}

// SetLobbyOpen closes the player's own lobby for others, for example once the
// game has started, or opens it again.
func (c *Client) SetLobbyOpen(lobby ID, open bool) error {
	return c.ask("Matchmaking.SetLobbyJoinable", uint64(lobby), open)
}

// LobbyData returns data of a lobby, or "". A key has at most 255 bytes.
func (c *Client) LobbyData(lobby ID, key string) string {
	return c.text("Matchmaking.GetLobbyData", uint64(lobby), key)
}

// SetLobbyData sets data of the player's own lobby. An empty value removes it.
func (c *Client) SetLobbyData(lobby ID, key, value string) error {
	if value == "" {
		return c.ask("Matchmaking.DeleteLobbyData", uint64(lobby), key)
	}
	return c.ask("Matchmaking.SetLobbyData", uint64(lobby), key, value)
}

// MemberData returns what a member has set about itself in a lobby.
func (c *Client) MemberData(lobby, member ID, key string) string {
	return c.text("Matchmaking.GetLobbyMemberData", uint64(lobby), uint64(member), key)
}

// SetMemberData sets data about this player in a lobby, such as "ready".
func (c *Client) SetMemberData(lobby ID, key, value string) error {
	return c.tell("Matchmaking.SetLobbyMemberData", uint64(lobby), key, value)
}

// InviteToLobby invites a friend without the overlay.
func (c *Client) InviteToLobby(lobby, friend ID) error {
	return c.ask("Matchmaking.InviteUserToLobby", uint64(lobby), uint64(friend))
}

const maxLobbyMessage = 4 << 10

// SendLobbyMessage sends up to 4 KiB to all in a lobby, as [LobbyMessage].
func (c *Client) SendLobbyMessage(lobby ID, data []byte) error {
	if len(data) == 0 || len(data) > maxLobbyMessage {
		return fmt.Errorf("steam: a lobby message of %d bytes, not 1 to %d", len(data), maxLobbyMessage)
	}
	return c.ask("Matchmaking.SendLobbyChatMsg", uint64(lobby), data, len(data))
}

func (s *Session) lobbyMessage(v steamlib.LobbyChat) Event {
	data := make([]byte, maxLobbyMessage)
	var from uint64
	var kind int32
	n := s.lib.Call("Matchmaking.GetLobbyChatEntry", v.Lobby, int32(v.Index), &from, data, len(data), &kind).Int()
	if kind != 1 || n <= 0 || n > len(data) {
		return nil // typing, for example
	}
	return LobbyMessage{ID(v.Lobby), ID(from), data[:n]}
}

// SetLobbyServer tells the members of the player's own lobby which server to
// play on: its Steam ID, its IPv4 address or both.
func (c *Client) SetLobbyServer(lobby, server ID, address netip.AddrPort) error {
	ip := uint32(0)
	if a := address.Addr().Unmap(); a.Is4() {
		b := a.As4()
		ip = binary.BigEndian.Uint32(b[:])
	} else if address.IsValid() {
		return fmt.Errorf("steam: %s is no IPv4 address", address)
	}
	return c.tell("Matchmaking.SetLobbyGameServer", uint64(lobby), ip, address.Port(), uint64(server))
}

// LobbyServer returns the server of a lobby. ok is false if none is set.
func (c *Client) LobbyServer(lobby ID) (server ID, address netip.AddrPort, ok bool) {
	var ip uint32
	var port uint16
	var id uint64
	_ = c.do(func() { ok = c.lib.Call("Matchmaking.GetLobbyGameServer", uint64(lobby), &ip, &port, &id).Bool() })
	if ip != 0 {
		address = netip.AddrPortFrom(netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, ip))), port)
	}
	return ID(id), address, ok
}
