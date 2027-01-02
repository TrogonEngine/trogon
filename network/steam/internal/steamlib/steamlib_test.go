package steamlib

import (
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/network/steam/internal/fakesteam"
)

// cType returns the letters of a C type in a prototype.
func cType(c string) string {
	c = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c), "const "))
	switch {
	case c == "char *":
		return "s"
	case strings.ContainsAny(c, "*&"):
		return "p"
	case c == "void", c == "bool", c == "float":
		return c[:1]
	case c == "Digital", c == "InputDigitalActionData_t":
		return "D"
	case c == "Analog", c == "InputAnalogActionData_t":
		return "A"
	case c == "uint16", c == "unsigned short":
		return "h"
	case c == "uint32", slices.Contains([]string{"AppId_t", "HAuthTicket", "ScreenshotHandle"}, c):
		return "u"
	case c == "int", c == "int32", c == "HSteamPipe", regexp.MustCompile(`^E[A-Z]`).MatchString(c):
		return "i"
	case strings.Contains(c, "int64"), strings.HasSuffix(c, "Handle_t"),
		slices.Contains([]string{"SteamAPICall_t", "SteamLeaderboard_t", "SteamLeaderboardEntries_t", "PublishedFileId_t"}, c):
		return "U"
	}
	return "?" + c
}

// prototypes reads the functions of C code as signatures by symbol.
func prototypes(code string) map[string]string {
	list := map[string]string{}
	split := regexp.MustCompile(`^(.*?[\s*])(\w+)$`)
	for _, m := range regexp.MustCompile(`(?m)^(?:S_)?API ([\w ]+?[ *]+)(?:S_CALLTYPE )?(\w+)\(([^)]*)\)`).FindAllStringSubmatch(code, -1) {
		args := ""
		for i, a := range strings.Split(m[3], ",") {
			a = strings.TrimSpace(a)
			p := split.FindStringSubmatch(a)
			if a == "" || a == "void" || i == 0 && strings.HasSuffix(a, "self") && strings.HasPrefix(m[2], "SteamAPI_ISteam") {
				continue
			}
			t := a
			if p != nil {
				t = p[1]
			}
			if strings.TrimSpace(t) == "SteamErrMsg *" {
				t = "void *"
			}
			args += cType(t)
		}
		list[m[2]] = args + ":" + cType(m[1])
	}
	return list
}

// checkPrototypes compares the table with C code. Where the table passes a
// text as bytes or the other way round, both are a pointer.
func checkPrototypes(t *testing.T, code string) {
	t.Helper()
	have := prototypes(code)
	same := strings.NewReplacer("s", "p")
	for _, s := range signatures() {
		want := s.args + ":" + s.result
		if got := have[s.symbol()]; same.Replace(got) != same.Replace(want) {
			t.Errorf("%s: the library has %q, the table %q", s.symbol(), got, want)
		}
	}
	for line := range strings.Lines(ClientInterfaces + "\n" + ServerInterfaces) {
		if getter := strings.Fields(line)[1]; have[getter] != ":p" {
			t.Errorf("%s: %q", getter, have[getter])
		}
	}
}

func TestFakeHasTheFunctions(t *testing.T) { checkPrototypes(t, fakesteam.Source) }

// sdk returns the folder of a Steamworks SDK, for tests that read its headers.
// They neither load its library nor contact Steam.
func sdk(t *testing.T) string {
	dir := os.Getenv("TROGON_STEAM_SDK")
	if dir == "" {
		t.Skip("set TROGON_STEAM_SDK to the sdk folder of Steamworks 1.64 to compare with it")
	}
	return dir
}

func TestSDKFunctions(t *testing.T) {
	dir := sdk(t)
	code := ""
	for _, name := range []string{"steam_api_flat.h", "steam_api.h", "steam_api_internal.h", "steam_gameserver.h"} {
		b, err := os.ReadFile(filepath.Join(dir, "public/steam", name))
		if err != nil {
			t.Fatal(err)
		}
		code += string(b) + "\n"
	}
	checkPrototypes(t, code)

	// The symbol table is read as a file. The library is not loaded.
	f, err := elf.Open(filepath.Join(dir, "redistributable_bin/linux64/libsteam_api.so"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	symbols, err := f.DynamicSymbols()
	if err != nil {
		t.Fatal(err)
	}
	exported := map[string]bool{}
	for _, s := range symbols {
		exported[s.Name] = s.Section != elf.SHN_UNDEF
	}
	for _, s := range signatures() {
		if !exported[s.symbol()] {
			t.Errorf("the library does not export %s", s.symbol())
		}
	}
}

// cStructs names the structs in C, with the callback number or 0.
func cStructs() []struct {
	name string
	id   int
	typ  reflect.Type
	size [2]int // packed to 4 and to 8 bytes, from SDK 1.64
} {
	type list = []struct {
		name string
		id   int
		typ  reflect.Type
		size [2]int
	}
	return list{
		{"SteamAPICallCompleted_t", IDCallCompleted, reflect.TypeFor[CallCompleted](), [2]int{16, 16}},
		{"ValidateAuthTicketResponse_t", IDAuthSession, reflect.TypeFor[AuthSession](), [2]int{20, 20}},
		{"GetAuthSessionTicketResponse_t", IDSessionTicket, reflect.TypeFor[SessionTicket](), [2]int{8, 8}},
		{"GetTicketForWebApiResponse_t", IDWebTicket, reflect.TypeFor[WebTicket](), [2]int{2572, 2572}},
		{"SteamServersConnected_t", IDServersConnected, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"SteamServersDisconnected_t", IDServersDisconnected, reflect.TypeFor[ServersDisconnected](), [2]int{4, 4}},
		{"SteamServerConnectFailure_t", IDConnectFailure, reflect.TypeFor[ConnectFailure](), [2]int{8, 8}},
		{"PersonaStateChange_t", IDPersonaChange, reflect.TypeFor[PersonaChange](), [2]int{12, 16}},
		{"GameOverlayActivated_t", IDOverlay, reflect.TypeFor[Overlay](), [2]int{12, 12}},
		{"GameLobbyJoinRequested_t", IDLobbyJoinRequest, reflect.TypeFor[LobbyJoinRequest](), [2]int{16, 16}},
		{"GameRichPresenceJoinRequested_t", IDPresenceJoin, reflect.TypeFor[PresenceJoin](), [2]int{264, 264}},
		{"FriendGameInfo_t", 0, reflect.TypeFor[FriendGame](), [2]int{24, 24}},
		{"LobbyInvite_t", IDLobbyInvite, reflect.TypeFor[LobbyInvite](), [2]int{24, 24}},
		{"LobbyEnter_t", IDLobbyEnter, reflect.TypeFor[LobbyEnter](), [2]int{20, 24}},
		{"LobbyDataUpdate_t", IDLobbyData, reflect.TypeFor[LobbyData](), [2]int{20, 24}},
		{"LobbyChatUpdate_t", IDLobbyMember, reflect.TypeFor[LobbyMember](), [2]int{28, 32}},
		{"LobbyChatMsg_t", IDLobbyChat, reflect.TypeFor[LobbyChat](), [2]int{24, 24}},
		{"LobbyMatchList_t", IDLobbyList, reflect.TypeFor[LobbyList](), [2]int{4, 4}},
		{"LobbyKicked_t", IDLobbyKicked, reflect.TypeFor[LobbyKicked](), [2]int{20, 24}},
		{"LobbyCreated_t", IDLobbyCreated, reflect.TypeFor[LobbyCreated](), [2]int{12, 16}},
		{"SteamShutdown_t", IDShutdown, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"AppResumingFromSuspend_t", IDResume, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"GamepadTextInputDismissed_t", IDTextInput, reflect.TypeFor[TextInput](), [2]int{12, 12}},
		{"FloatingGamepadTextInputDismissed_t", IDKeyboardClosed, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"DlcInstalled_t", IDDLCInstalled, reflect.TypeFor[DLCInstalled](), [2]int{4, 4}},
		{"NewUrlLaunchParameters_t", IDLaunchURL, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"UserStatsStored_t", IDStatsStored, reflect.TypeFor[StatsStored](), [2]int{12, 16}},
		{"LeaderboardFindResult_t", IDLeaderboardFound, reflect.TypeFor[LeaderboardFound](), [2]int{12, 16}},
		{"LeaderboardScoresDownloaded_t", IDLeaderboardScores, reflect.TypeFor[LeaderboardScores](), [2]int{20, 24}},
		{"LeaderboardScoreUploaded_t", IDLeaderboardUpload, reflect.TypeFor[LeaderboardUpload](), [2]int{28, 32}},
		{"LeaderboardEntry_t", 0, reflect.TypeFor[LeaderboardEntry](), [2]int{28, 32}},
		{"RemoteStorageSubscribePublishedFileResult_t", IDSubscribed, reflect.TypeFor[ItemResult](), [2]int{12, 16}},
		{"RemoteStorageUnsubscribePublishedFileResult_t", IDUnsubscribed, reflect.TypeFor[ItemResult](), [2]int{12, 16}},
		{"RemoteStorageFileWriteAsyncComplete_t", IDFileWritten, reflect.TypeFor[FileWritten](), [2]int{4, 4}},
		{"RemoteStorageFileReadAsyncComplete_t", IDFileRead, reflect.TypeFor[FileRead](), [2]int{20, 24}},
		{"ScreenshotReady_t", IDScreenshotReady, reflect.TypeFor[ScreenshotReady](), [2]int{8, 8}},
		{"ScreenshotRequested_t", IDScreenshotRequest, reflect.TypeFor[struct{}](), [2]int{1, 1}},
		{"SteamUGCQueryCompleted_t", IDItemQuery, reflect.TypeFor[ItemQuery](), [2]int{280, 280}},
		{"CreateItemResult_t", IDItemCreated, reflect.TypeFor[ItemCreated](), [2]int{16, 24}},
		{"SubmitItemUpdateResult_t", IDItemSubmitted, reflect.TypeFor[ItemSubmitted](), [2]int{16, 16}},
		{"ItemInstalled_t", IDItemInstalled, reflect.TypeFor[ItemInstalled](), [2]int{28, 32}},
		{"DownloadItemResult_t", IDItemDownloaded, reflect.TypeFor[ItemDownloaded](), [2]int{16, 24}},
		{"SteamUGCDetails_t", 0, reflect.TypeFor[ItemDetails](), [2]int{9772, 9784}},
	}
}

func TestStructSizes(t *testing.T) {
	for _, s := range cStructs() {
		for i, pack := range []int{4, 8} {
			if n := layout(s.typ, pack, func(int, int) {}); n != s.size[i] {
				t.Errorf("%s packed to %d: %d bytes, want %d", s.name, pack, n, s.size[i])
			}
		}
	}
}

// TestSDKStructs compiles a program that prints the layouts in the headers,
// once as on Linux and once with the packing of Windows.
func TestSDKStructs(t *testing.T) {
	dir := sdk(t)
	cc, err := exec.LookPath("c++")
	if err != nil {
		t.Skip("no C++ compiler")
	}
	var code, want4, want8 strings.Builder
	code.WriteString("#include <cstddef>\n#include <cstdio>\n#include \"steam/steam_api.h\"\n#include \"steam/steam_gameserver.h\"\nint main() {\n")
	add := func(name string, id int, typ reflect.Type) {
		fmt.Fprintf(&code, "printf(\"%s %%zu\", sizeof(%s));\n", name, name)
		if id != 0 {
			fmt.Fprintf(&code, "printf(\" id %%d\", (int)%s::k_iCallback);\n", name)
		}
		for i := range typ.NumField() {
			field := typ.Field(i).Tag.Get("c")
			fmt.Fprintf(&code, "printf(\" %s %%zu+%%zu\", offsetof(%s, %s), sizeof(%s::%s));\n", field, name, field, name, field)
		}
		code.WriteString("puts(\"\");\n")
		for pack, w := range map[int]*strings.Builder{4: &want4, 8: &want8} {
			fields := ""
			size := layout(typ, pack, func(i, at int) {
				fields += fmt.Sprintf(" %s %d+%d", typ.Field(i).Tag.Get("c"), at, typ.Field(i).Type.Size())
			})
			fmt.Fprintf(w, "%s %d", name, size)
			if id != 0 {
				fmt.Fprintf(w, " id %d", id)
			}
			w.WriteString(fields + "\n")
		}
	}
	for _, s := range cStructs() {
		add(s.name, s.id, s.typ)
	}
	code.WriteString(`printf("%zu %d %d ", sizeof(SteamNetworkingIdentity), (int)k_ESteamNetworkingIdentityType_SteamID, (int)SteamNetworkingMessagesSessionRequest_t::k_iCallback);
printf("%d ", (int)SteamNetworkingMessagesSessionFailed_t::k_iCallback);
printf("%zu %zu %zu ", offsetof(SteamNetworkingIdentity, m_cbSize), offsetof(SteamNetworkingIdentity, m_steamID64), offsetof(SteamNetConnectionInfo_t, m_identityRemote));
printf("%zu %zu ", offsetof(SteamNetworkingMessage_t, m_cbSize), offsetof(SteamNetworkingMessage_t, m_identityPeer));
printf("%zu %zu ", offsetof(CallbackMsg_t, m_pubParam), offsetof(CallbackMsg_t, m_cubParam));
printf("%zu %zu %zu ", offsetof(InputAnalogActionData_t, x), offsetof(InputAnalogActionData_t, y), offsetof(InputAnalogActionData_t, bActive));
printf("%zu\n", offsetof(SteamParamStringArray_t, m_nNumStrings));
}
`)
	rest := fmt.Sprintf("%d %d %d %d 4 8 0 8 16 8 16 4 8 12 8\n", IdentitySize, identitySteamID, IDSessionRequest, IDSessionFailed)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "layout.cc")
	if err := os.WriteFile(source, []byte(code.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		pack, flag, want string
	}{{"4", "-D__linux__=1", want4.String()}, {"8", "-U__linux__", want8.String()}} {
		exe := filepath.Join(tmp, "layout"+tt.pack)
		// Nothing is linked but the program: it only prints constants.
		if out, err := exec.Command(cc, "-w", tt.flag, "-I"+filepath.Join(dir, "public"), "-Wl,--unresolved-symbols=ignore-all", "-o", exe, source).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		out, err := exec.Command(exe).Output()
		if err != nil {
			t.Fatal(err)
		}
		got, want := strings.Split(string(out), "\n"), strings.Split(tt.want+rest, "\n")
		for i := range max(len(got), len(want)) {
			if i >= len(got) || i >= len(want) || got[i] != want[i] {
				t.Errorf("packed to %s, line %d:\n got %q\nwant %q", tt.pack, i+1, slices.Concat(got, make([]string, len(want)))[i], slices.Concat(want, make([]string, len(got)))[i])
			}
		}
	}

	headers, err := filepath.Glob(filepath.Join(dir, "public/steam/isteam*.h"))
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, h := range headers {
		b, err := os.ReadFile(h)
		if err != nil {
			t.Fatal(err)
		}
		all += string(b)
	}
	for _, v := range strings.Split(strings.TrimSuffix(ServerVersions, "\x00"), "\x00") {
		if !strings.Contains(all, `"`+v+`"`) {
			t.Errorf("the headers have no interface %s", v)
		}
	}
}

func TestDecode(t *testing.T) {
	data := []byte{1, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0}
	small, err := decode[LobbyCreated](data[:12], 4)
	if err != nil || small != (LobbyCreated{1, 2}) {
		t.Errorf("packed to 4: %+v, %v", small, err)
	}
	large, err := decode[LobbyCreated](data, 8)
	if err != nil || large != (LobbyCreated{1, 3 << 32}) {
		t.Errorf("packed to 8: %+v, %v", large, err)
	}
	if _, err := decode[LobbyCreated](data[:12], 8); err == nil {
		t.Error("read a struct that is too short")
	}
}

func TestIdentity(t *testing.T) {
	const id = 0x0110000100000001
	b := Identity(id)
	if got := IdentityID(b); got != id {
		t.Errorf("got %x", got)
	}
	b[0] = 1 // an IP address
	if got := IdentityID(b); got != 0 {
		t.Errorf("an address became the Steam ID %x", got)
	}
	if IdentityID(nil) != 0 {
		t.Error("no identity became a Steam ID")
	}
}

func TestOpen(t *testing.T) {
	path := fakesteam.Build(t)
	if _, err := Open("libsteam_api.so"); err == nil {
		t.Error("opened a library without its folder")
	}
	if _, err := Open(path + ".missing"); err == nil {
		t.Error("opened a file that is not there")
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(){
		"unknown function":   func() { l.Call("User.Nothing") },
		"unbound interface":  func() { l.Call("User.GetSteamID") },
		"too few arguments":  func() { l.Call("SteamAPI_RestartAppIfNecessary") },
		"the wrong argument": func() { l.Call("SteamAPI_RestartAppIfNecessary", 480) },
	} {
		if !panics(f) {
			t.Errorf("%s: no panic", name)
		}
	}
	if l.Call("SteamAPI_RestartAppIfNecessary", uint32(480)).Bool() {
		t.Error("the fake asked for a restart")
	}
}

func panics(f func()) (yes bool) {
	defer func() { yes = recover() != nil }()
	f()
	return
}
