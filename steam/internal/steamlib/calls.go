package steamlib

import "strings"

// functions lists the functions that a library must have, by interface, with
// their arguments and result:
//
//	v nothing   b bool      h uint16   i int32 or an enum
//	u uint32    U 64 bits   f float32  s text     p pointer
//	D InputDigitalActionData_t         A InputAnalogActionData_t
//
// The functions of an interface get its pointer as an extra first argument.
const functions = `
-
SteamAPI_InitFlat p:i
SteamAPI_Shutdown :v
SteamAPI_RestartAppIfNecessary u:b
SteamAPI_GetHSteamPipe :i
SteamAPI_ManualDispatch_Init :v
SteamAPI_ManualDispatch_RunFrame i:v
SteamAPI_ManualDispatch_GetNextCallback ip:b
SteamAPI_ManualDispatch_FreeLastCallback i:v
SteamAPI_ManualDispatch_GetAPICallResult iUpiip:b
SteamAPI_SteamNetworkingMessage_t_Release p:v
SteamInternal_GameServer_Init_V2 uhhissp:i
SteamGameServer_Shutdown :v
SteamGameServer_GetHSteamPipe :i

User
BLoggedOn :b
GetSteamID :U
GetAuthSessionTicket pipp:u
GetAuthTicketForWebApi s:u
BeginAuthSession piU:i
EndAuthSession U:v
CancelAuthTicket u:v

Friends
GetPersonaName :s
GetFriendCount i:i
GetFriendByIndex ii:U
GetFriendPersonaState U:i
GetFriendPersonaName U:s
GetFriendGamePlayed Up:b
GetMediumFriendAvatar U:i
ActivateGameOverlay s:v
ActivateGameOverlayToUser sU:v
ActivateGameOverlayToWebPage si:v
ActivateGameOverlayToStore ui:v
ActivateGameOverlayInviteDialog U:v
SetRichPresence ss:b
ClearRichPresence :v
GetFriendRichPresence Us:s
InviteUserToGame Us:b
SetPlayedWith U:v

Utils
GetImageSize ipp:b
GetImageRGBA ipi:b
IsOverlayEnabled :b
SetOverlayNotificationPosition i:v
ShowGamepadTextInput iisus:b
GetEnteredGamepadTextLength :u
GetEnteredGamepadTextInput pu:b
ShowFloatingGamepadTextInput iiiii:b
DismissFloatingGamepadTextInput :b
GetSteamUILanguage :s
IsSteamInBigPictureMode :b
IsSteamRunningOnSteamDeck :b

UserStats
GetStatInt32 sp:b
GetStatFloat sp:b
SetStatInt32 si:b
SetStatFloat sf:b
GetAchievementAndUnlockTime spp:b
SetAchievement s:b
StoreStats :b
ResetAllStats b:b
FindOrCreateLeaderboard sii:U
FindLeaderboard s:U
GetLeaderboardEntryCount U:i
DownloadLeaderboardEntries Uiii:U
GetDownloadedLeaderboardEntry Uippi:b
UploadLeaderboardScore Uiipi:U

Apps
BIsSubscribed :b
BIsSubscribedApp u:b
BIsSubscribedFromFamilySharing :b
BIsDlcInstalled u:b
GetAppOwner :U
GetCurrentGameLanguage :s
GetDLCCount :i
BGetDLCDataByIndex ipppi:b
InstallDLC u:v
UninstallDLC u:v
GetDlcDownloadProgress upp:b
GetLaunchCommandLine pi:i
GetCurrentBetaName pi:b

RemoteStorage
FileWriteAsync spu:U
FileReadAsync suu:U
FileReadAsyncComplete Upu:b
FileDelete s:b
FileExists s:b
GetFileSize s:i
GetFileTimestamp s:U
GetFileCount :i
GetFileNameAndSize ip:s
GetQuota pp:b
IsCloudEnabledForAccount :b
IsCloudEnabledForApp :b

Matchmaking
RequestLobbyList :U
AddRequestLobbyListStringFilter ssi:v
AddRequestLobbyListNumericalFilter sii:v
AddRequestLobbyListFilterSlotsAvailable i:v
AddRequestLobbyListDistanceFilter i:v
AddRequestLobbyListResultCountFilter i:v
GetLobbyByIndex i:U
CreateLobby ii:U
JoinLobby U:U
LeaveLobby U:v
InviteUserToLobby UU:b
GetNumLobbyMembers U:i
GetLobbyMemberByIndex Ui:U
GetLobbyMemberLimit U:i
SetLobbyMemberLimit Ui:b
GetLobbyData Us:s
SetLobbyData Uss:b
DeleteLobbyData Us:b
GetLobbyMemberData UUs:s
SetLobbyMemberData Uss:v
SendLobbyChatMsg Upi:b
GetLobbyChatEntry Uippip:i
SetLobbyGameServer UuhU:v
GetLobbyGameServer Uppp:b
SetLobbyType Ui:b
SetLobbyJoinable Ub:b
GetLobbyOwner U:U
SetLobbyOwner UU:b

NetworkingMessages
SendMessageToUser ppuii:i
ReceiveMessagesOnChannel ipi:i
AcceptSessionWithUser p:b
CloseChannelWithUser pi:b

NetworkingUtils
InitRelayNetworkAccess :v
GetRelayNetworkStatus p:i

Input
Init b:b
Shutdown :b
SetInputActionManifestFilePath s:b
RunFrame b:v
GetConnectedControllers p:i
GetInputTypeForHandle U:i
GetActionSetHandle s:U
ActivateActionSet UU:v
GetDigitalActionHandle s:U
GetDigitalActionData UU:D
GetDigitalActionOrigins UUUp:i
GetAnalogActionHandle s:U
GetAnalogActionData UU:A
GetAnalogActionOrigins UUUp:i
GetGlyphPNGForActionOrigin iiu:s
GetStringForActionOrigin i:s
TriggerVibration Uhh:v
ShowBindingPanel U:b

UGC
CreateQueryAllUGCRequestPage iiuuu:U
SetSearchText Us:b
AddRequiredTag Us:b
SendQueryUGCRequest U:U
GetQueryUGCResult Uup:b
ReleaseQueryUGCRequest U:b
CreateItem ui:U
StartItemUpdate uU:U
SetItemTitle Us:b
SetItemDescription Us:b
SetItemVisibility Ui:b
SetItemTags Upb:b
SetItemContent Us:b
SetItemPreview Us:b
SubmitItemUpdate Us:U
GetItemUpdateProgress Upp:i
SubscribeItem U:U
UnsubscribeItem U:U
GetNumSubscribedItems b:u
GetSubscribedItems pub:u
GetItemState U:u
GetItemInstallInfo Uppup:b
GetItemDownloadInfo Upp:b
DownloadItem Ub:b

Screenshots
WriteScreenshot puii:u
TriggerScreenshot :v
HookScreenshots b:v

GameServer
SetProduct s:v
SetModDir s:v
SetGameDescription s:v
SetDedicatedServer b:v
LogOn s:v
LogOnAnonymous :v
LogOff :v
BLoggedOn :b
GetSteamID :U
SetMaxPlayerCount i:v
SetServerName s:v
SetMapName s:v
SetPasswordProtected b:v
SetGameTags s:v
SetAdvertiseServerActive b:v
BeginAuthSession piU:i
EndAuthSession U:v
`

// signature is a function's name, interface and types.
type signature struct {
	name, iface  string // iface is "" for a plain function
	args, result string
}

// symbol returns the name in the library.
func (s signature) symbol() string {
	if s.iface == "" {
		return s.name
	}
	return "SteamAPI_ISteam" + s.iface + "_" + s.name
}

func signatures() []signature {
	var list []signature
	iface := ""
	for line := range strings.Lines(functions) {
		name, types, ok := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case name == "":
		case !ok:
			iface = strings.Trim(name, "-")
		default:
			args, result, _ := strings.Cut(types, ":")
			list = append(list, signature{name, iface, args, result})
		}
	}
	return list
}

// ClientInterfaces are the functions that return the interfaces of a player.
const ClientInterfaces = `User SteamAPI_SteamUser_v023
Friends SteamAPI_SteamFriends_v018
Utils SteamAPI_SteamUtils_v010
UserStats SteamAPI_SteamUserStats_v013
Apps SteamAPI_SteamApps_v009
RemoteStorage SteamAPI_SteamRemoteStorage_v016
Matchmaking SteamAPI_SteamMatchmaking_v009
NetworkingMessages SteamAPI_SteamNetworkingMessages_SteamAPI_v002
NetworkingUtils SteamAPI_SteamNetworkingUtils_SteamAPI_v004
Input SteamAPI_SteamInput_v006
UGC SteamAPI_SteamUGC_v021
Screenshots SteamAPI_SteamScreenshots_v003`

// ServerInterfaces are those of a game server.
const ServerInterfaces = `GameServer SteamAPI_SteamGameServer_v015
NetworkingMessages SteamAPI_SteamGameServerNetworkingMessages_SteamAPI_v002
NetworkingUtils SteamAPI_SteamNetworkingUtils_SteamAPI_v004`

// ServerVersions is what a game server asks the Steam client library for. It
// ends with two zero bytes, one of them added to every text.
const ServerVersions = "SteamUtils010\x00SteamNetworkingUtils004\x00SteamGameServer015\x00" +
	"SteamGameServerStats001\x00STEAMHTTP_INTERFACE_VERSION003\x00STEAMINVENTORY_INTERFACE_V003\x00" +
	"SteamNetworking006\x00SteamNetworkingMessages002\x00SteamNetworkingSockets012\x00" +
	"STEAMUGC_INTERFACE_VERSION021\x00"
