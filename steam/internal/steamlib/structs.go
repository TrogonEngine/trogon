// Package steamlib calls the library of the Steamworks SDK without cgo. It is
// the only package of the engine's Steam support that uses unsafe or foreign
// calls. The names, types and layouts are those of SDK 1.64.
package steamlib

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"runtime"
)

// Strings is passed as a SteamParamStringArray_t.
type Strings []string

// SteamID is a CSteamID, which C++ code puts at any offset.
type SteamID uint64

// Steam packs its structs to 4 bytes on Linux and macOS and to 8 on Windows,
// whatever the compiler does by default.
func packing() int {
	if runtime.GOOS == "windows" {
		return 8
	}
	return 4
}

// layout calls f with the offset of each field of t and returns the size.
// Fields are numbers, bools and arrays of bytes.
func layout(t reflect.Type, pack int, f func(field, offset int)) int {
	size, widest := 0, 1
	for i := range t.NumField() {
		ft := t.Field(i).Type
		n, a := int(ft.Size()), 1
		if ft.Kind() != reflect.Array && ft != reflect.TypeFor[SteamID]() {
			a = min(n, pack)
		}
		size = (size + a - 1) / a * a
		f(i, size)
		size += n
		widest = max(widest, a)
	}
	// An empty struct has one byte in C++.
	return max((size+widest-1)/widest*widest, 1)
}

// Size returns the size in C of the struct T.
func Size[T any]() int { return layout(reflect.TypeFor[T](), packing(), func(int, int) {}) }

// Decode reads a struct as C laid it out.
func Decode[T any](data []byte) (T, error) { return decode[T](data, packing()) }

func decode[T any](data []byte, pack int) (v T, err error) {
	t := reflect.TypeFor[T]()
	if n := layout(t, pack, func(int, int) {}); len(data) < n {
		return v, fmt.Errorf("steam: %s has %d bytes instead of %d", t.Name(), len(data), n)
	}
	s := reflect.ValueOf(&v).Elem()
	layout(t, pack, func(i, at int) {
		field, b := s.Field(i), data[at:]
		switch field.Kind() {
		case reflect.Bool:
			field.SetBool(b[0] != 0)
		case reflect.Uint8:
			field.SetUint(uint64(b[0]))
		case reflect.Uint16:
			field.SetUint(uint64(binary.LittleEndian.Uint16(b)))
		case reflect.Uint32:
			field.SetUint(uint64(binary.LittleEndian.Uint32(b)))
		case reflect.Uint64:
			field.SetUint(binary.LittleEndian.Uint64(b))
		case reflect.Int32:
			field.SetInt(int64(int32(binary.LittleEndian.Uint32(b))))
		case reflect.Float32:
			field.SetFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))))
		default:
			reflect.Copy(field, reflect.ValueOf(b[:field.Len()]))
		}
	})
	return v, nil
}

// Text returns the text in a C array.
func Text(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// IdentitySize is the size of a SteamNetworkingIdentity.
const IdentitySize = 136

const identitySteamID = 16

// Identity returns the SteamNetworkingIdentity of a Steam ID.
func Identity(id uint64) []byte {
	b := make([]byte, IdentitySize)
	binary.LittleEndian.PutUint32(b, identitySteamID)
	binary.LittleEndian.PutUint32(b[4:], 8)
	binary.LittleEndian.PutUint64(b[8:], id)
	return b
}

// IdentityID returns the Steam ID in a SteamNetworkingIdentity, or 0.
func IdentityID(b []byte) uint64 {
	if len(b) < IdentitySize || binary.LittleEndian.Uint32(b) != identitySteamID {
		return 0
	}
	return binary.LittleEndian.Uint64(b[8:])
}

// The numbers of the callbacks and call results.
const (
	IDAuthSession         = 143
	IDWebTicket           = 168
	IDSessionTicket       = 163
	IDServersConnected    = 101
	IDServersDisconnected = 103
	IDConnectFailure      = 102

	IDPersonaChange     = 304
	IDOverlay           = 331
	IDLobbyJoinRequest  = 333
	IDPresenceJoin      = 337
	IDLobbyInvite       = 503
	IDLobbyEnter        = 504
	IDLobbyData         = 505
	IDLobbyMember       = 506
	IDLobbyChat         = 507
	IDLobbyList         = 510
	IDLobbyKicked       = 512
	IDLobbyCreated      = 513
	IDCallCompleted     = 703
	IDShutdown          = 704
	IDTextInput         = 714
	IDResume            = 736
	IDKeyboardClosed    = 738
	IDDLCInstalled      = 1005
	IDLaunchURL         = 1014
	IDStatsStored       = 1102
	IDLeaderboardFound  = 1104
	IDLeaderboardScores = 1105
	IDLeaderboardUpload = 1106
	IDSessionRequest    = 1251
	IDSessionFailed     = 1252
	IDSubscribed        = 1313
	IDUnsubscribed      = 1315
	IDFileWritten       = 1331
	IDFileRead          = 1332
	IDScreenshotReady   = 2301
	IDScreenshotRequest = 2302
	IDItemQuery         = 3401
	IDItemCreated       = 3403
	IDItemSubmitted     = 3404
	IDItemInstalled     = 3405
	IDItemDownloaded    = 3406
)

// The structs of callbacks, call results and calls. The tags name the C
// fields for the test against the SDK.
type (
	CallCompleted struct {
		Call uint64 `c:"m_hAsyncCall"`
		ID   int32  `c:"m_iCallback"`
		Size uint32 `c:"m_cubParam"`
	}
	AuthSession struct {
		User   SteamID `c:"m_SteamID"`
		Result int32   `c:"m_eAuthSessionResponse"`
		Owner  SteamID `c:"m_OwnerSteamID"`
	}
	SessionTicket struct {
		Ticket uint32 `c:"m_hAuthTicket"`
		Result int32  `c:"m_eResult"`
	}
	WebTicket struct {
		Ticket uint32     `c:"m_hAuthTicket"`
		Result int32      `c:"m_eResult"`
		Size   int32      `c:"m_cubTicket"`
		Data   [2560]byte `c:"m_rgubTicket"`
	}
	ServersDisconnected struct {
		Result int32 `c:"m_eResult"`
	}
	ConnectFailure struct {
		Result   int32 `c:"m_eResult"`
		Retrying bool  `c:"m_bStillRetrying"`
	}
	PersonaChange struct {
		User  uint64 `c:"m_ulSteamID"`
		Flags int32  `c:"m_nChangeFlags"`
	}
	Overlay struct {
		Active  uint8  `c:"m_bActive"`
		ByUser  bool   `c:"m_bUserInitiated"`
		App     uint32 `c:"m_nAppID"`
		Process uint32 `c:"m_dwOverlayPID"`
	}
	LobbyJoinRequest struct {
		Lobby  SteamID `c:"m_steamIDLobby"`
		Friend SteamID `c:"m_steamIDFriend"`
	}
	PresenceJoin struct {
		Friend  SteamID   `c:"m_steamIDFriend"`
		Connect [256]byte `c:"m_rgchConnect"`
	}
	FriendGame struct {
		Game      uint64  `c:"m_gameID"`
		IP        uint32  `c:"m_unGameIP"`
		Port      uint16  `c:"m_usGamePort"`
		QueryPort uint16  `c:"m_usQueryPort"`
		Lobby     SteamID `c:"m_steamIDLobby"`
	}
	LobbyInvite struct {
		User  uint64 `c:"m_ulSteamIDUser"`
		Lobby uint64 `c:"m_ulSteamIDLobby"`
		Game  uint64 `c:"m_ulGameID"`
	}
	LobbyEnter struct {
		Lobby       uint64 `c:"m_ulSteamIDLobby"`
		Permissions uint32 `c:"m_rgfChatPermissions"`
		Locked      bool   `c:"m_bLocked"`
		Response    uint32 `c:"m_EChatRoomEnterResponse"`
	}
	LobbyData struct {
		Lobby   uint64 `c:"m_ulSteamIDLobby"`
		Member  uint64 `c:"m_ulSteamIDMember"`
		Success uint8  `c:"m_bSuccess"`
	}
	LobbyMember struct {
		Lobby  uint64 `c:"m_ulSteamIDLobby"`
		User   uint64 `c:"m_ulSteamIDUserChanged"`
		By     uint64 `c:"m_ulSteamIDMakingChange"`
		Change uint32 `c:"m_rgfChatMemberStateChange"`
	}
	LobbyChat struct {
		Lobby uint64 `c:"m_ulSteamIDLobby"`
		User  uint64 `c:"m_ulSteamIDUser"`
		Type  uint8  `c:"m_eChatEntryType"`
		Index uint32 `c:"m_iChatID"`
	}
	LobbyList struct {
		Count uint32 `c:"m_nLobbiesMatching"`
	}
	LobbyKicked struct {
		Lobby        uint64 `c:"m_ulSteamIDLobby"`
		Admin        uint64 `c:"m_ulSteamIDAdmin"`
		Disconnected uint8  `c:"m_bKickedDueToDisconnect"`
	}
	LobbyCreated struct {
		Result int32  `c:"m_eResult"`
		Lobby  uint64 `c:"m_ulSteamIDLobby"`
	}
	TextInput struct {
		Submitted bool   `c:"m_bSubmitted"`
		Length    uint32 `c:"m_unSubmittedText"`
		App       uint32 `c:"m_unAppID"`
	}
	DLCInstalled struct {
		App uint32 `c:"m_nAppID"`
	}
	StatsStored struct {
		Game   uint64 `c:"m_nGameID"`
		Result int32  `c:"m_eResult"`
	}
	LeaderboardFound struct {
		Board uint64 `c:"m_hSteamLeaderboard"`
		Found uint8  `c:"m_bLeaderboardFound"`
	}
	LeaderboardScores struct {
		Board   uint64 `c:"m_hSteamLeaderboard"`
		Entries uint64 `c:"m_hSteamLeaderboardEntries"`
		Count   int32  `c:"m_cEntryCount"`
	}
	LeaderboardUpload struct {
		Success uint8  `c:"m_bSuccess"`
		Board   uint64 `c:"m_hSteamLeaderboard"`
		Score   int32  `c:"m_nScore"`
		Changed uint8  `c:"m_bScoreChanged"`
		Rank    int32  `c:"m_nGlobalRankNew"`
		Before  int32  `c:"m_nGlobalRankPrevious"`
	}
	LeaderboardEntry struct {
		User    SteamID `c:"m_steamIDUser"`
		Rank    int32   `c:"m_nGlobalRank"`
		Score   int32   `c:"m_nScore"`
		Details int32   `c:"m_cDetails"`
		Content uint64  `c:"m_hUGC"`
	}
	ItemResult struct { // subscribed or unsubscribed
		Result int32  `c:"m_eResult"`
		Item   uint64 `c:"m_nPublishedFileId"`
	}
	FileWritten struct {
		Result int32 `c:"m_eResult"`
	}
	FileRead struct {
		Call   uint64 `c:"m_hFileReadAsync"`
		Result int32  `c:"m_eResult"`
		Offset uint32 `c:"m_nOffset"`
		Size   uint32 `c:"m_cubRead"`
	}
	ScreenshotReady struct {
		Shot   uint32 `c:"m_hLocal"`
		Result int32  `c:"m_eResult"`
	}
	ItemQuery struct {
		Query  uint64    `c:"m_handle"`
		Result int32     `c:"m_eResult"`
		Count  uint32    `c:"m_unNumResultsReturned"`
		Total  uint32    `c:"m_unTotalMatchingResults"`
		Cached bool      `c:"m_bCachedData"`
		Cursor [256]byte `c:"m_rgchNextCursor"`
	}
	ItemCreated struct {
		Result    int32  `c:"m_eResult"`
		Item      uint64 `c:"m_nPublishedFileId"`
		Agreement bool   `c:"m_bUserNeedsToAcceptWorkshopLegalAgreement"`
	}
	ItemSubmitted struct {
		Result    int32  `c:"m_eResult"`
		Agreement bool   `c:"m_bUserNeedsToAcceptWorkshopLegalAgreement"`
		Item      uint64 `c:"m_nPublishedFileId"`
	}
	ItemInstalled struct {
		App      uint32 `c:"m_unAppID"`
		Item     uint64 `c:"m_nPublishedFileId"`
		Content  uint64 `c:"m_hLegacyContent"`
		Manifest uint64 `c:"m_unManifestID"`
	}
	ItemDownloaded struct {
		App    uint32 `c:"m_unAppID"`
		Item   uint64 `c:"m_nPublishedFileId"`
		Result int32  `c:"m_eResult"`
	}
	ItemDetails struct {
		Item            uint64     `c:"m_nPublishedFileId"`
		Result          int32      `c:"m_eResult"`
		Type            int32      `c:"m_eFileType"`
		Creator         uint32     `c:"m_nCreatorAppID"`
		Consumer        uint32     `c:"m_nConsumerAppID"`
		Title           [129]byte  `c:"m_rgchTitle"`
		Description     [8000]byte `c:"m_rgchDescription"`
		Owner           uint64     `c:"m_ulSteamIDOwner"`
		Created         uint32     `c:"m_rtimeCreated"`
		Updated         uint32     `c:"m_rtimeUpdated"`
		Added           uint32     `c:"m_rtimeAddedToUserList"`
		Visibility      int32      `c:"m_eVisibility"`
		Banned          bool       `c:"m_bBanned"`
		Accepted        bool       `c:"m_bAcceptedForUse"`
		TagsCut         bool       `c:"m_bTagsTruncated"`
		Tags            [1025]byte `c:"m_rgchTags"`
		File            uint64     `c:"m_hFile"`
		PreviewFile     uint64     `c:"m_hPreviewFile"`
		FileName        [260]byte  `c:"m_pchFileName"`
		FileSize        int32      `c:"m_nFileSize"`
		PreviewFileSize int32      `c:"m_nPreviewFileSize"`
		URL             [256]byte  `c:"m_rgchURL"`
		VotesUp         uint32     `c:"m_unVotesUp"`
		VotesDown       uint32     `c:"m_unVotesDown"`
		Score           float32    `c:"m_flScore"`
		Children        uint32     `c:"m_unNumChildren"`
		Size            uint64     `c:"m_ulTotalFilesSize"`
	}
	// AnalogAction is packed to single bytes in C, which moves nothing.
	AnalogAction struct {
		Mode   int32   `c:"eMode"`
		X      float32 `c:"x"`
		Y      float32 `c:"y"`
		Active bool    `c:"bActive"`
	}
)
