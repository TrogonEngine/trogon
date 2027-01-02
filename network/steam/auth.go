package steam

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// TicketError is why a player's ticket is not good, an EAuthSessionResponse.
type TicketError int32

// Error implements error.
func (e TicketError) Error() string {
	text := map[TicketError]string{
		1: "the player is not connected to Steam", 2: "the player does not own the game",
		3: "the player is banned", 4: "the account plays elsewhere", 5: "the check for cheats timed out",
		6: "the ticket was cancelled", 7: "the ticket was used before", 8: "the ticket is not valid",
		9: "the player is banned from this game", 10: "the ticket is for another server",
	}[e]
	if text == "" {
		text = "the ticket was refused"
	}
	return fmt.Sprintf("steam: %s (%d)", text, int32(e))
}

// Ticket proves to a server who a player is and that the player owns the
// game. It is a secret between the two.
type Ticket struct {
	Data   []byte
	client *Client
	handle uint32
}

// AuthTicket returns a ticket for one server or player, who passes it to
// [Session.CheckTicket]. Send it over an encrypted connection, such as
// [netcode], and cancel it when the game with that server ends.
func (c *Client) AuthTicket(ctx context.Context, server ID) (*Ticket, error) {
	t := &Ticket{client: c}
	r, err := expect(ctx, c.Session, steamlib.IDSessionTicket, func() error {
		data, size := make([]byte, 1024), uint32(0)
		t.handle = c.lib.Call("User.GetAuthSessionTicket", data, len(data), &size, steamlib.Identity(uint64(server))).Uint32()
		if t.handle == 0 || size > uint32(len(data)) {
			return ErrRefused
		}
		t.Data = data[:size]
		return nil
	}, func(v steamlib.SessionTicket) bool { return v.Ticket == t.handle })
	return t.done(err, r.Result)
}

// WebTicket returns a ticket for the game's own web service. The service
// checks it with ISteamUserAuth/AuthenticateUserTicket, where it names the
// same identity.
func (c *Client) WebTicket(ctx context.Context, identity string) (*Ticket, error) {
	t := &Ticket{client: c}
	r, err := expect(ctx, c.Session, steamlib.IDWebTicket, func() error {
		if t.handle = c.lib.Call("User.GetAuthTicketForWebApi", identity).Uint32(); t.handle == 0 {
			return ErrRefused
		}
		return nil
	}, func(v steamlib.WebTicket) bool { return v.Ticket == t.handle })
	t.Data = r.Data[:min(max(r.Size, 0), int32(len(r.Data)))]
	return t.done(err, r.Result)
}

func (t *Ticket) done(err error, code int32) (*Ticket, error) {
	if err == nil {
		err = result(code)
	}
	if err != nil {
		if t.handle != 0 {
			_ = t.Cancel()
		}
		return nil, err
	}
	return t, nil
}

// Cancel makes the ticket worthless. The server hears of it.
func (t *Ticket) Cancel() error { return t.client.tell("User.CancelAuthTicket", t.handle) }

func (s *Session) authority() string {
	if s.server {
		return "GameServer."
	}
	return "User."
}

// CheckTicket checks the ticket of a player who joins. If it returns nil the
// player may wait at the door: [PlayerChecked] has Steam's answer. Call
// [Session.EndTicket] when the player leaves. Take player from
// [AddressID], not from what the player says.
func (s *Session) CheckTicket(player ID, ticket []byte) error {
	code := 0
	if err := s.do(func() {
		code = s.lib.Call(s.authority()+"BeginAuthSession", ticket, len(ticket), uint64(player)).Int()
	}); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("steam: the ticket is not valid: %s",
			[]string{"damaged", "the player is already here", "of another version", "of another game", "expired", "unknown reason"}[min(max(code, 1), 6)-1])
	}
	return nil
}

// EndTicket ends the check of a player who has left.
func (s *Session) EndTicket(player ID) error {
	return s.tell(s.authority()+"EndAuthSession", uint64(player))
}

// WaitConnected waits for the connection to Steam's servers. A game server
// has no ID before.
func (s *Session) WaitConnected(ctx context.Context) error {
	connected := func() error {
		if s.lib.Call(s.authority() + "BLoggedOn").Bool() {
			return errConnected
		}
		return nil
	}
	_, err := expect(ctx, s, steamlib.IDServersConnected, connected, func(struct{}) bool { return true })
	if err == errConnected {
		return nil
	}
	if err == context.DeadlineExceeded {
		return fmt.Errorf("%w: %w", online.ErrOffline, err)
	}
	return err
}
