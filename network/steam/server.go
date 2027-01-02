package steam

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

var errConnected = errors.New("steam: connected already")

// ServerConfig says how to start a game server.
type ServerConfig struct {
	// Library is the path of the SDK's library, as in [Config].
	Library string
	// Address has the IPv4 address to use, or 0.0.0.0 for all, and the port
	// that players connect to.
	Address netip.AddrPort
	// QueryPort answers the server browser. It must be another port.
	QueryPort uint16
	Version   string // such as "1.2.0.0"
	Product   string // the name of the game, usually its app ID
	// Token is the secret of a server with an account, from
	// steamcommunity.com/dev/managegameservers. Read it from the environment
	// or a file, never from the game's code. Empty means a server without an
	// account.
	Token string
	// Listed shows the server in the browser.
	Listed bool
	ServerInfo
}

// ServerInfo is what the server browser shows.
type ServerInfo struct {
	Name, Map  string
	Tags       string // separated by commas
	MaxPlayers int
	Password   bool // one is needed
}

// Server is Steam for a dedicated server. It needs no Steam client and no
// player. Its working directory has a file steam_appid.txt with the app ID, or
// the environment has SteamAppId.
type Server struct{ *Session }

// OpenServer starts a game server. Like [Open] it always returns a server. A
// process has either a client or a server.
func OpenServer(cfg ServerConfig) (*Server, error) {
	address := cfg.Address.Addr().Unmap()
	if !address.Is4() {
		err := fmt.Errorf("%w: the server needs an IPv4 address", ErrUnavailable)
		return &Server{&Session{why: err}}, err
	}
	b := address.As4()
	s, err := open(cfg.Library, func(s *Session) error {
		s.server = true
		mode := 1
		if cfg.Listed {
			mode = 2
		}
		if err := started("SteamGameServer_Init", func(message []byte) int {
			return s.lib.Call("SteamInternal_GameServer_Init_V2", binary.BigEndian.Uint32(b[:]), cfg.Address.Port(), cfg.QueryPort, mode, cfg.Version, steamlib.ServerVersions, message).Int()
		}); err != nil {
			return err
		}
		s.stop = func() {
			s.lib.Call("GameServer.LogOff")
			s.lib.Call("SteamGameServer_Shutdown")
		}
		s.pipe = int32(s.lib.Call("SteamGameServer_GetHSteamPipe").Int())
		if err := s.lib.Bind(steamlib.ServerInterfaces); err != nil {
			s.stop = func() { s.lib.Call("SteamGameServer_Shutdown") }
			return err
		}
		// These have to be known before the server logs on.
		s.lib.Call("GameServer.SetProduct", cfg.Product)
		s.lib.Call("GameServer.SetModDir", cfg.Product)
		s.lib.Call("GameServer.SetGameDescription", cfg.Product)
		s.lib.Call("GameServer.SetDedicatedServer", true)
		s.show(cfg.ServerInfo)
		if cfg.Token == "" {
			s.lib.Call("GameServer.LogOnAnonymous")
		} else {
			s.lib.Call("GameServer.LogOn", cfg.Token)
		}
		s.lib.Call("GameServer.SetAdvertiseServerActive", cfg.Listed)
		return nil
	})
	return &Server{s}, err
}

func (s *Session) show(i ServerInfo) {
	s.lib.Call("GameServer.SetServerName", i.Name)
	s.lib.Call("GameServer.SetMapName", i.Map)
	s.lib.Call("GameServer.SetGameTags", i.Tags)
	s.lib.Call("GameServer.SetMaxPlayerCount", i.MaxPlayers)
	s.lib.Call("GameServer.SetPasswordProtected", i.Password)
}

// Show changes what the server browser shows.
func (s *Server) Show(i ServerInfo) error { return s.do(func() { s.show(i) }) }

// ID returns the server's ID. It is good once [Session.WaitConnected] has
// returned.
func (s *Server) ID() ID {
	return get(s.Session, func() ID { return ID(s.lib.Call("GameServer.GetSteamID").Uint64()) })
}

// Connected reports whether there is a connection to Steam's servers.
func (s *Server) Connected() bool { return s.is("GameServer.BLoggedOn") }
