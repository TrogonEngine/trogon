// A stand-in for the Steam library with one player, two friends and a
// Workshop, all in memory. Tests steer it with rich presence: a key that
// starts with "fake:" sets a switch.
#include <pthread.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef int32_t int32;
typedef int64_t int64;
typedef uint8_t uint8;
typedef uint16_t uint16;
typedef uint32_t uint32;
typedef uint64_t uint64;

#define API __attribute__((visibility("default")))
#ifndef INIT_RESULT
#define INIT_RESULT 0
#endif
#ifndef RESTART
#define RESTART 0
#endif

#define ME 0x0110000100000001ull
#define ANA 0x0110000100000002ull
#define BOB 0x0110000100000003ull
#define SERVER 0x0140000000000009ull
#define OK 1

#define CHECK(c) do { if (!(c)) { fprintf(stderr, "fake Steam: %s: %s\n", __func__, #c); abort(); } } while (0)

static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static bool running, manual;
static pthread_t owner[3]; // the thread that opened each pipe

// Switches.
static bool logged_on = true, cloud = true, overlay = true, hold, same_second;
static uint64 quota = 1000000;
static int store_result = OK, write_result = OK;
static char unreadable[256]; // the name of a file
static char item_folder[512];

#pragma pack(push, 4)

// Callbacks and call results.

typedef struct { int32 user, id; uint8 *data; int32 size; } CallbackMsg;
typedef struct { int id, size; uint8 *data; } Event;
static Event events[3][256];
static int event_count[3];
static Event results[1024];
static uint64 calls;

static void push(int pipe, int id, const void *data, int size) {
	pthread_mutex_lock(&lock);
	CHECK(event_count[pipe] < 256);
	Event *e = &events[pipe][event_count[pipe]++];
	e->id = id, e->size = size, e->data = malloc(size + 1);
	memcpy(e->data, data, size);
	pthread_mutex_unlock(&lock);
}

static uint64 finish(int id, const void *data, int size) {
	uint64 call = ++calls;
	CHECK(call < 1024);
	results[call] = (Event){id, size, malloc(size)};
	memcpy(results[call].data, data, size);
	struct { uint64 call; int32 id; uint32 size; } done = {call, id, size};
	if (!hold) push(1, 703, &done, sizeof done);
	return call;
}

API int SteamAPI_InitFlat(char *error) {
	if (INIT_RESULT) {
		strcpy(error, "no Steam here");
		return INIT_RESULT;
	}
	running = true, owner[1] = pthread_self();
	return 0;
}
API void SteamAPI_Shutdown(void) { CHECK(pthread_equal(owner[1], pthread_self())); running = false; }
API bool SteamAPI_RestartAppIfNecessary(uint32 app) { return RESTART && app != 0; }
API int32 SteamAPI_GetHSteamPipe(void) { return 1; }
API void SteamAPI_ManualDispatch_Init(void) { manual = true; }
API void SteamAPI_ManualDispatch_RunFrame(int32 pipe) { CHECK(manual && pthread_equal(owner[pipe], pthread_self())); }
API bool SteamAPI_ManualDispatch_GetNextCallback(int32 pipe, CallbackMsg *m) {
	CHECK(pthread_equal(owner[pipe], pthread_self()));
	pthread_mutex_lock(&lock);
	bool any = event_count[pipe] > 0;
	if (any) {
		Event *e = &events[pipe][0];
		*m = (CallbackMsg){1, e->id, e->data, e->size};
	}
	pthread_mutex_unlock(&lock);
	return any;
}
API void SteamAPI_ManualDispatch_FreeLastCallback(int32 pipe) {
	pthread_mutex_lock(&lock);
	CHECK(event_count[pipe] > 0);
	// Spoil the data, so that a reader that kept the pointer is found out.
	memset(events[pipe][0].data, 0xee, events[pipe][0].size);
	memmove(&events[pipe][0], &events[pipe][1], --event_count[pipe] * sizeof(Event));
	pthread_mutex_unlock(&lock);
}
API bool SteamAPI_ManualDispatch_GetAPICallResult(int32 pipe, uint64 call, void *data, int size, int id, bool *failed) {
	Event *e = &results[call];
	if (call > calls || e->id != id || e->size != size) return false;
	memcpy(data, e->data, size);
	*failed = false;
	return true;
}

// Interfaces.

static int client, server;
#define SELF(kind) CHECK(self == &kind && (&kind == &server || running))

API void *SteamAPI_SteamUser_v023(void) { return &client; }
API void *SteamAPI_SteamFriends_v018(void) { return &client; }
API void *SteamAPI_SteamUtils_v010(void) { return &client; }
API void *SteamAPI_SteamUserStats_v013(void) { return &client; }
API void *SteamAPI_SteamApps_v009(void) { return &client; }
API void *SteamAPI_SteamRemoteStorage_v016(void) { return &client; }
API void *SteamAPI_SteamMatchmaking_v009(void) { return &client; }
API void *SteamAPI_SteamNetworkingMessages_SteamAPI_v002(void) { return &client; }
API void *SteamAPI_SteamNetworkingUtils_SteamAPI_v004(void) { return &client; }
API void *SteamAPI_SteamInput_v006(void) { return &client; }
API void *SteamAPI_SteamUGC_v021(void) { return &client; }
API void *SteamAPI_SteamScreenshots_v003(void) { return &client; }
API void *SteamAPI_SteamGameServer_v015(void) { return &server; }
API void *SteamAPI_SteamGameServerNetworkingMessages_SteamAPI_v002(void) { return &server; }

// User.

static uint32 tickets;

static uint32 ticket(int pipe) {
	struct { uint32 ticket; int32 result; } r = {++tickets, OK};
	push(pipe, 163, &r, sizeof r);
	return tickets;
}
static int begin(int pipe, const void *data, int size, uint64 user) {
	if (size != 6 || memcmp(data, "ticket", 6)) return 1;
	struct { uint64 user; int32 result; uint64 owner; } r = {user, 0, user};
	push(pipe, 143, &r, sizeof r);
	return 0;
}
API bool SteamAPI_ISteamUser_BLoggedOn(void *self) { SELF(client); return logged_on; }
API uint64 SteamAPI_ISteamUser_GetSteamID(void *self) { SELF(client); return ME; }
API uint32 SteamAPI_ISteamUser_GetAuthSessionTicket(void *self, void *data, int max, uint32 *size, const void *identity) {
	CHECK(max >= 1024 && *(int32 *)identity == 16);
	memcpy(data, "ticket", *size = 6);
	return ticket(1);
}
API uint32 SteamAPI_ISteamUser_GetAuthTicketForWebApi(void *self, const char *identity) {
	struct { uint32 ticket; int32 result, size; uint8 data[2560]; } r = {++tickets, OK, 3, "web"};
	push(1, 168, &r, sizeof r);
	return tickets;
}
API int SteamAPI_ISteamUser_BeginAuthSession(void *self, const void *data, int size, uint64 user) { return begin(1, data, size, user); }
API void SteamAPI_ISteamUser_EndAuthSession(void *self, uint64 user) {}
API void SteamAPI_ISteamUser_CancelAuthTicket(void *self, uint32 ticket) { CHECK(ticket && ticket <= tickets); }

// Friends.

static char presence[256], opened[256];

static void set(const char *key, const char *value) {
	uint64 n = strtoull(value, 0, 10);
	if (!strcmp(key, "logged_on")) logged_on = n;
	else if (!strcmp(key, "cloud")) cloud = n;
	else if (!strcmp(key, "overlay")) overlay = n;
	else if (!strcmp(key, "hold")) hold = n;
	else if (!strcmp(key, "same_second")) same_second = n; // file times stand still
	else if (!strcmp(key, "quota")) quota = n;
	else if (!strcmp(key, "store_result")) store_result = n;
	else if (!strcmp(key, "write_result")) write_result = n;
	else if (!strcmp(key, "unreadable")) strcpy(unreadable, value);
	else if (!strcmp(key, "item_folder")) strcpy(item_folder, value);
	else if (!strcmp(key, "push")) { // a callback: its number and its data in hex
		uint8 data[512];
		int size = 0;
		const char *hex = strchr(value, ' ') + 1;
		for (unsigned b; sscanf(hex, "%2x", &b) == 1; hex += 2) data[size++] = b;
		push(1, n, data, size);
	} else CHECK(!"known switch");
}
API const char *SteamAPI_ISteamFriends_GetPersonaName(void *self) { SELF(client); return "Jonas ☂"; }
API int SteamAPI_ISteamFriends_GetFriendCount(void *self, int flags) { CHECK(flags == 4); return 2; }
API uint64 SteamAPI_ISteamFriends_GetFriendByIndex(void *self, int i, int flags) { return i ? BOB : ANA; }
API int SteamAPI_ISteamFriends_GetFriendPersonaState(void *self, uint64 id) { return id == ANA; }
API const char *SteamAPI_ISteamFriends_GetFriendPersonaName(void *self, uint64 id) { return id == ANA ? "Ana" : id == BOB ? "Bob" : ""; }
API bool SteamAPI_ISteamFriends_GetFriendGamePlayed(void *self, uint64 id, void *info) {
	struct { uint64 game; uint32 ip; uint16 port, query; uint64 lobby; } g = {480, 0, 0, 0, 0x0186000000000001ull};
	if (id != ANA) return false;
	memcpy(info, &g, sizeof g);
	return true;
}
API int SteamAPI_ISteamFriends_GetMediumFriendAvatar(void *self, uint64 id) { return id == ANA ? 7 : 0; }
API void SteamAPI_ISteamFriends_ActivateGameOverlay(void *self, const char *dialog) { strcpy(opened, dialog); }
API void SteamAPI_ISteamFriends_ActivateGameOverlayToUser(void *self, const char *dialog, uint64 id) { strcpy(opened, dialog); }
API void SteamAPI_ISteamFriends_ActivateGameOverlayToWebPage(void *self, const char *url, int mode) { strcpy(opened, url); }
API void SteamAPI_ISteamFriends_ActivateGameOverlayToStore(void *self, uint32 app, int flag) { sprintf(opened, "store %u", app); }
API void SteamAPI_ISteamFriends_ActivateGameOverlayInviteDialog(void *self, uint64 lobby) { strcpy(opened, "invite"); }
API bool SteamAPI_ISteamFriends_SetRichPresence(void *self, const char *key, const char *value) {
	SELF(client);
	if (!strncmp(key, "fake:", 5)) set(key + 5, value);
	else if (strlen(value) >= 256) return false;
	else strcpy(presence, value);
	return true;
}
API void SteamAPI_ISteamFriends_ClearRichPresence(void *self) { presence[0] = 0; }
API const char *SteamAPI_ISteamFriends_GetFriendRichPresence(void *self, uint64 id, const char *key) {
	return !strcmp(key, "fake:opened") ? opened : presence;
}
API bool SteamAPI_ISteamFriends_InviteUserToGame(void *self, uint64 id, const char *connect) { return id == ANA; }
API void SteamAPI_ISteamFriends_SetPlayedWith(void *self, uint64 id) {}

// Utils.

static char typed[] = "olá";

API bool SteamAPI_ISteamUtils_GetImageSize(void *self, int image, uint32 *w, uint32 *h) { *w = 2, *h = 1; return image == 7; }
API bool SteamAPI_ISteamUtils_GetImageRGBA(void *self, int image, uint8 *data, int size) {
	for (int i = 0; i < size; i++) data[i] = i;
	return image == 7 && size == 8;
}
API bool SteamAPI_ISteamUtils_IsOverlayEnabled(void *self) { return overlay; }
API void SteamAPI_ISteamUtils_SetOverlayNotificationPosition(void *self, int position) { CHECK(position >= 0 && position < 4); }
API bool SteamAPI_ISteamUtils_ShowGamepadTextInput(void *self, int mode, int lines, const char *title, uint32 max, const char *old) {
	struct { bool submitted; uint32 length, app; } r = {true, sizeof typed, 480};
	push(1, 714, &r, sizeof r);
	return !strcmp(title, "Name") && !strcmp(old, "x") && max == 20;
}
API uint32 SteamAPI_ISteamUtils_GetEnteredGamepadTextLength(void *self) { return sizeof typed; }
API bool SteamAPI_ISteamUtils_GetEnteredGamepadTextInput(void *self, char *text, uint32 size) { memcpy(text, typed, size); return size == sizeof typed; }
API bool SteamAPI_ISteamUtils_ShowFloatingGamepadTextInput(void *self, int mode, int x, int y, int w, int h) { return x == 1 && y == 2 && w == 3 && h == 4; }
API bool SteamAPI_ISteamUtils_DismissFloatingGamepadTextInput(void *self) { return true; }
API const char *SteamAPI_ISteamUtils_GetSteamUILanguage(void *self) { return "brazilian"; }
API bool SteamAPI_ISteamUtils_IsSteamInBigPictureMode(void *self) { return true; }
API bool SteamAPI_ISteamUtils_IsSteamRunningOnSteamDeck(void *self) { return true; }

// Stats, achievements and leaderboards.

static int32 crabs, score = 500;
static float distance;
static uint32 won, crab_friend; // when they were unlocked
static bool won_new, crab_new;

API bool SteamAPI_ISteamUserStats_GetStatInt32(void *self, const char *name, int32 *value) { *value = crabs; return !strcmp(name, "crabs"); }
API bool SteamAPI_ISteamUserStats_GetStatFloat(void *self, const char *name, float *value) { *value = distance; return !strcmp(name, "distance"); }
API bool SteamAPI_ISteamUserStats_SetStatInt32(void *self, const char *name, int32 value) {
	if (strcmp(name, "crabs")) return false;
	crabs = value;
	return true;
}
API bool SteamAPI_ISteamUserStats_SetStatFloat(void *self, const char *name, float value) {
	if (strcmp(name, "distance")) return false;
	distance = value;
	return true;
}
API bool SteamAPI_ISteamUserStats_GetAchievementAndUnlockTime(void *self, const char *name, bool *unlocked, uint32 *at) {
	uint32 *a = !strcmp(name, "WIN") ? &won : !strcmp(name, "CRABS") ? &crab_friend : 0;
	if (!a) return false;
	*unlocked = *a, *at = *a;
	return true;
}
API bool SteamAPI_ISteamUserStats_SetAchievement(void *self, const char *name) {
	if (!strcmp(name, "WIN")) won = 1700000000, won_new = true;
	else if (!strcmp(name, "CRABS")) crab_friend = 1700000001, crab_new = true;
	else return false;
	return true;
}
API bool SteamAPI_ISteamUserStats_StoreStats(void *self) {
	struct { uint64 game; int32 result; } r = {480, store_result};
	if (!hold) push(1, 1102, &r, sizeof r);
	return true;
}
API bool SteamAPI_ISteamUserStats_ResetAllStats(void *self, bool achievements) {
	crabs = distance = 0;
	if (achievements) won = crab_friend = 0;
	return true;
}
static uint64 board(bool found) {
	struct { uint64 board; uint8 found; } r = {found ? 5 : 0, found};
	return finish(1104, &r, sizeof r);
}
API uint64 SteamAPI_ISteamUserStats_FindOrCreateLeaderboard(void *self, const char *name, int sort, int display) { CHECK(sort == 2 && display == 1); return board(true); }
API uint64 SteamAPI_ISteamUserStats_FindLeaderboard(void *self, const char *name) { return board(!strcmp(name, "best")); }
API int SteamAPI_ISteamUserStats_GetLeaderboardEntryCount(void *self, uint64 board) { return 2; }
API uint64 SteamAPI_ISteamUserStats_DownloadLeaderboardEntries(void *self, uint64 board, int request, int from, int to) {
	struct { uint64 board, entries; int32 count; } r = {board, 9, 2};
	CHECK(board == 5);
	return finish(1105, &r, sizeof r);
}
API bool SteamAPI_ISteamUserStats_GetDownloadedLeaderboardEntry(void *self, uint64 entries, int i, void *entry, int32 *details, int max) {
	struct { uint64 user; int32 rank, score, details; uint64 content; } e = {i ? ME : ANA, i + 1, i ? score : 900, 2, ~0ull};
	if (entries != 9) return false;
	memcpy(entry, &e, sizeof e);
	details[0] = 11, details[1] = -12;
	return max >= 2;
}
API uint64 SteamAPI_ISteamUserStats_UploadLeaderboardScore(void *self, uint64 board, int method, int32 value, const int32 *details, int count) {
	bool changed = method == 2 || value > score;
	struct { uint8 success; uint64 board; int32 score; uint8 changed; int32 rank, before; } r = {1, board, value, changed, 1, 2};
	CHECK(count == 2 && details[0] == 1 && details[1] == -2);
	if (changed) score = value;
	return finish(1106, &r, sizeof r);
}

// Apps.

API bool SteamAPI_ISteamApps_BIsSubscribed(void *self) { return true; }
API bool SteamAPI_ISteamApps_BIsSubscribedApp(void *self, uint32 app) { return app == 481; }
API bool SteamAPI_ISteamApps_BIsSubscribedFromFamilySharing(void *self) { return false; }
API bool SteamAPI_ISteamApps_BIsDlcInstalled(void *self, uint32 app) { return app == 481; }
API uint64 SteamAPI_ISteamApps_GetAppOwner(void *self) { return ME; }
API const char *SteamAPI_ISteamApps_GetCurrentGameLanguage(void *self) { return "portuguese"; }
API int SteamAPI_ISteamApps_GetDLCCount(void *self) { return 2; }
API bool SteamAPI_ISteamApps_BGetDLCDataByIndex(void *self, int i, uint32 *app, bool *available, char *name, int size) {
	*app = 481 + i, *available = true;
	snprintf(name, size, "Pack %d", i + 1);
	return i < 2;
}
API void SteamAPI_ISteamApps_InstallDLC(void *self, uint32 app) { push(1, 1005, &app, sizeof app); }
API void SteamAPI_ISteamApps_UninstallDLC(void *self, uint32 app) {}
API bool SteamAPI_ISteamApps_GetDlcDownloadProgress(void *self, uint32 app, uint64 *done, uint64 *total) { *done = 1, *total = 4; return app == 482; }
API int SteamAPI_ISteamApps_GetLaunchCommandLine(void *self, char *line, int size) { return snprintf(line, size, "+connect_lobby 7") + 1; }
API bool SteamAPI_ISteamApps_GetCurrentBetaName(void *self, char *name, int size) { snprintf(name, size, "nightly"); return true; }

// Cloud.

typedef struct { char name[260]; uint8 *data; int32 size; int64 time; } File;
static File files[32];
static int64 file_time = 1000;

static File *file(const char *name) {
	for (int i = 0; i < 32; i++) if (files[i].data && !strcmp(files[i].name, name)) return &files[i];
	return 0;
}
static uint64 used(void) {
	uint64 n = 0;
	for (int i = 0; i < 32; i++) if (files[i].data) n += files[i].size;
	return n;
}
API uint64 SteamAPI_ISteamRemoteStorage_FileWriteAsync(void *self, const char *name, const void *data, uint32 size) {
	int32 result = write_result;
	File *f = file(name);
	for (int i = 0; !f; i++) if (!files[i].data) f = &files[i];
	if (result == OK) {
		free(f->data);
		strcpy(f->name, name);
		f->data = malloc(size + 1), f->size = size, f->time = same_second ? file_time : file_time++;
		memcpy(f->data, data, size);
	}
	return finish(1331, &result, sizeof result);
}
API uint64 SteamAPI_ISteamRemoteStorage_FileReadAsync(void *self, const char *name, uint32 offset, uint32 size) {
	File *f = file(name);
	if (!f || offset + size > f->size) return 0;
	struct { uint64 call; int32 result; uint32 offset, size; } r = {calls + 1, strcmp(name, unreadable) ? OK : 37, offset, size};
	results[0] = (Event){0, f->size, f->data};
	return finish(1332, &r, sizeof r);
}
API bool SteamAPI_ISteamRemoteStorage_FileReadAsyncComplete(void *self, uint64 call, void *data, uint32 size) {
	if (size > results[0].size) return false;
	memcpy(data, results[0].data, size);
	return true;
}
API bool SteamAPI_ISteamRemoteStorage_FileDelete(void *self, const char *name) {
	File *f = file(name);
	if (!f) return false;
	free(f->data), f->data = 0;
	return true;
}
API bool SteamAPI_ISteamRemoteStorage_FileExists(void *self, const char *name) { return file(name); }
API int32 SteamAPI_ISteamRemoteStorage_GetFileSize(void *self, const char *name) { return file(name) ? file(name)->size : 0; }
API int64 SteamAPI_ISteamRemoteStorage_GetFileTimestamp(void *self, const char *name) { return file(name) ? file(name)->time : 0; }
API int32 SteamAPI_ISteamRemoteStorage_GetFileCount(void *self) {
	int n = 0;
	for (int i = 0; i < 32; i++) n += files[i].data != 0;
	return n;
}
API const char *SteamAPI_ISteamRemoteStorage_GetFileNameAndSize(void *self, int n, int32 *size) {
	for (int i = 0; i < 32; i++) if (files[i].data && !n--) { *size = files[i].size; return files[i].name; }
	return "";
}
API bool SteamAPI_ISteamRemoteStorage_GetQuota(void *self, uint64 *total, uint64 *left) { *total = quota, *left = quota - used(); return true; }
API bool SteamAPI_ISteamRemoteStorage_IsCloudEnabledForAccount(void *self) { return cloud; }
API bool SteamAPI_ISteamRemoteStorage_IsCloudEnabledForApp(void *self) { return true; }

// Lobbies.

typedef struct { uint64 id, owner, members[8]; int count, limit; char mode[64], ready[64]; uint32 ip; uint16 port; uint64 server; } Lobby;
static Lobby lobbies[8] = {{0x0186000000000001ull, ANA, {ANA}, 1, 4, "coop"}};
static int lobby_count = 1;
static char filter[64], chat[4096];
static int chat_size;

static Lobby *lobby(uint64 id) {
	for (int i = 0; i < lobby_count; i++) if (lobbies[i].id == id) return &lobbies[i];
	return 0;
}
static uint64 enter(Lobby *l) {
	struct { uint64 lobby; uint32 permissions; bool locked; uint32 response; } r = {l ? l->id : 0, 0, false, l ? 1 : 2};
	if (l) l->members[l->count++] = ME, push(1, 504, &r, sizeof r);
	return finish(504, &r, sizeof r);
}
API uint64 SteamAPI_ISteamMatchmaking_RequestLobbyList(void *self) {
	uint32 n = 0;
	for (int i = 0; i < lobby_count; i++) n += !filter[0] || !strcmp(filter, lobbies[i].mode);
	filter[0] = 0;
	return finish(510, &n, sizeof n);
}
API void SteamAPI_ISteamMatchmaking_AddRequestLobbyListStringFilter(void *self, const char *key, const char *value, int compare) { CHECK(!strcmp(key, "mode") && !compare); strcpy(filter, value); }
API void SteamAPI_ISteamMatchmaking_AddRequestLobbyListNumericalFilter(void *self, const char *key, int value, int compare) { CHECK(value == -3 && compare == -2); }
API void SteamAPI_ISteamMatchmaking_AddRequestLobbyListFilterSlotsAvailable(void *self, int slots) {}
API void SteamAPI_ISteamMatchmaking_AddRequestLobbyListDistanceFilter(void *self, int distance) {}
API void SteamAPI_ISteamMatchmaking_AddRequestLobbyListResultCountFilter(void *self, int count) {}
API uint64 SteamAPI_ISteamMatchmaking_GetLobbyByIndex(void *self, int i) { return lobbies[i].id; }
API uint64 SteamAPI_ISteamMatchmaking_CreateLobby(void *self, int type, int limit) {
	Lobby *l = &lobbies[lobby_count];
	*l = (Lobby){0x0186000000000001ull + lobby_count++, ME, {ME}, 1, limit};
	struct { int32 result; uint64 lobby; } r = {OK, l->id};
	return finish(513, &r, sizeof r);
}
API uint64 SteamAPI_ISteamMatchmaking_JoinLobby(void *self, uint64 id) { return enter(lobby(id)); }
API void SteamAPI_ISteamMatchmaking_LeaveLobby(void *self, uint64 id) { lobby(id)->count--; }
API bool SteamAPI_ISteamMatchmaking_InviteUserToLobby(void *self, uint64 id, uint64 user) { return lobby(id) && user == ANA; }
API int SteamAPI_ISteamMatchmaking_GetNumLobbyMembers(void *self, uint64 id) { return lobby(id) ? lobby(id)->count : 0; }
API uint64 SteamAPI_ISteamMatchmaking_GetLobbyMemberByIndex(void *self, uint64 id, int i) { return lobby(id)->members[i]; }
API int SteamAPI_ISteamMatchmaking_GetLobbyMemberLimit(void *self, uint64 id) { return lobby(id)->limit; }
API bool SteamAPI_ISteamMatchmaking_SetLobbyMemberLimit(void *self, uint64 id, int limit) { lobby(id)->limit = limit; return true; }
API const char *SteamAPI_ISteamMatchmaking_GetLobbyData(void *self, uint64 id, const char *key) { return lobby(id) && !strcmp(key, "mode") ? lobby(id)->mode : ""; }
API bool SteamAPI_ISteamMatchmaking_SetLobbyData(void *self, uint64 id, const char *key, const char *value) {
	if (!lobby(id) || lobby(id)->owner != ME) return false;
	CHECK(!strcmp(key, "mode"));
	strcpy(lobby(id)->mode, value);
	struct { uint64 lobby, member; uint8 success; } r = {id, id, 1};
	push(1, 505, &r, sizeof r);
	return true;
}
API bool SteamAPI_ISteamMatchmaking_DeleteLobbyData(void *self, uint64 id, const char *key) { lobby(id)->mode[0] = 0; return true; }
API const char *SteamAPI_ISteamMatchmaking_GetLobbyMemberData(void *self, uint64 id, uint64 user, const char *key) { return user == ME ? lobby(id)->ready : ""; }
API void SteamAPI_ISteamMatchmaking_SetLobbyMemberData(void *self, uint64 id, const char *key, const char *value) { strcpy(lobby(id)->ready, value); }
API bool SteamAPI_ISteamMatchmaking_SendLobbyChatMsg(void *self, uint64 id, const void *data, int size) {
	struct { uint64 lobby, user; uint8 type; uint32 index; } r = {id, ME, 1, 3};
	memcpy(chat, data, chat_size = size);
	push(1, 507, &r, sizeof r);
	return true;
}
API int SteamAPI_ISteamMatchmaking_GetLobbyChatEntry(void *self, uint64 id, int index, uint64 *user, void *data, int max, int *type) {
	CHECK(index == 3 && max >= chat_size);
	memcpy(data, chat, chat_size);
	*user = ME, *type = 1;
	return chat_size;
}
API void SteamAPI_ISteamMatchmaking_SetLobbyGameServer(void *self, uint64 id, uint32 ip, uint16 port, uint64 server) {
	lobby(id)->ip = ip, lobby(id)->port = port, lobby(id)->server = server;
}
API bool SteamAPI_ISteamMatchmaking_GetLobbyGameServer(void *self, uint64 id, uint32 *ip, uint16 *port, uint64 *server) {
	*ip = lobby(id)->ip, *port = lobby(id)->port, *server = lobby(id)->server;
	return *ip || *server;
}
API bool SteamAPI_ISteamMatchmaking_SetLobbyType(void *self, uint64 id, int type) { return lobby(id) && type >= 0 && type < 4; }
API bool SteamAPI_ISteamMatchmaking_SetLobbyJoinable(void *self, uint64 id, bool joinable) { return lobby(id); }
API uint64 SteamAPI_ISteamMatchmaking_GetLobbyOwner(void *self, uint64 id) { return lobby(id) ? lobby(id)->owner : 0; }
API bool SteamAPI_ISteamMatchmaking_SetLobbyOwner(void *self, uint64 id, uint64 user) { lobby(id)->owner = user; return true; }

// Messages between the player and the game server. One to anybody else comes
// back as if that user had answered with the same.

#pragma pack(pop)
typedef struct Message {
	void *data;
	int size;
	uint32 conn;
	uint8 from[136];
	int64 conn_data, time, number;
	void *free_data, *free_message;
	int channel, flags;
	int64 user_data;
	uint16 lane, pad;
	uint64 to;
	struct Message *next;
} Message;
static Message *messages;
static bool accepted[2] = {false, false};

static uint64 identity(const void *p) {
	int32 head[2];
	uint64 id;
	memcpy(head, p, 8), memcpy(&id, (const char *)p + 8, 8);
	CHECK(head[0] == 16 && head[1] == 8);
	return id;
}
API int SteamAPI_ISteamNetworkingMessages_SendMessageToUser(void *self, const void *to, const void *data, uint32 size, int flags, int channel) {
	CHECK(flags == 33);
	uint64 from = self == &server ? SERVER : ME, id = identity(to);
	bool echo = id != SERVER && id != ME;
	Message *m = calloc(1, sizeof *m), **end;
	m->data = malloc(size), m->size = size, m->channel = channel;
	memcpy(m->data, data, size);
	int32 head[2] = {16, 8};
	uint64 sender = echo ? id : from;
	memcpy(m->from, head, 8), memcpy(m->from + 8, &sender, 8);
	m->to = echo ? from : id;
	pthread_mutex_lock(&lock);
	for (end = &messages; *end; end = &(*end)->next) {}
	*end = m;
	accepted[self == &server] = true;
	bool ask = !echo && !accepted[id == SERVER];
	pthread_mutex_unlock(&lock);
	if (ask) push(id == SERVER ? 2 : 1, 1251, m->from, 136);
	return OK;
}
API int SteamAPI_ISteamNetworkingMessages_ReceiveMessagesOnChannel(void *self, int channel, Message **out, int max) {
	uint64 me = self == &server ? SERVER : ME;
	int n = 0;
	pthread_mutex_lock(&lock);
	for (Message **m = &messages; *m && n < max && accepted[self == &server];) {
		if ((*m)->to == me && (*m)->channel == channel) out[n++] = *m, *m = (*m)->next;
		else m = &(*m)->next;
	}
	pthread_mutex_unlock(&lock);
	return n;
}
API void SteamAPI_SteamNetworkingMessage_t_Release(Message *self) { free(self->data), free(self); }
API bool SteamAPI_ISteamNetworkingMessages_AcceptSessionWithUser(void *self, const void *user) { return accepted[self == &server] = true; }
API bool SteamAPI_ISteamNetworkingMessages_CloseChannelWithUser(void *self, const void *user, int channel) { return identity(user); }
API void SteamAPI_ISteamNetworkingUtils_InitRelayNetworkAccess(void *self) {}
API int SteamAPI_ISteamNetworkingUtils_GetRelayNetworkStatus(void *self, void *details) { return 100; }

// Input.

typedef struct { bool state, active; } Digital;
typedef struct __attribute__((packed)) { int32 mode; float x, y; bool active; } Analog;
static uint64 action_set;
static int rumble;

API bool SteamAPI_ISteamInput_Init(void *self, bool explicit_frame) { return explicit_frame; }
API bool SteamAPI_ISteamInput_Shutdown(void *self) { return true; }
API bool SteamAPI_ISteamInput_SetInputActionManifestFilePath(void *self, const char *path) { return path[0] == '/'; }
API void SteamAPI_ISteamInput_RunFrame(void *self, bool reserved) {}
API int SteamAPI_ISteamInput_GetConnectedControllers(void *self, uint64 *out) { out[0] = 77; return 1; }
API int SteamAPI_ISteamInput_GetInputTypeForHandle(void *self, uint64 controller) { return 13; }
API uint64 SteamAPI_ISteamInput_GetActionSetHandle(void *self, const char *name) { return !strcmp(name, "walk") ? 21 : 0; }
API void SteamAPI_ISteamInput_ActivateActionSet(void *self, uint64 controller, uint64 set) { CHECK(controller == 77); action_set = set; }
API uint64 SteamAPI_ISteamInput_GetDigitalActionHandle(void *self, const char *name) { return !strcmp(name, "jump") ? 31 : 0; }
API Digital SteamAPI_ISteamInput_GetDigitalActionData(void *self, uint64 controller, uint64 action) { return (Digital){action == 31, action_set == 21}; }
API int SteamAPI_ISteamInput_GetDigitalActionOrigins(void *self, uint64 controller, uint64 set, uint64 action, int *out) { out[0] = 4; return 1; }
API uint64 SteamAPI_ISteamInput_GetAnalogActionHandle(void *self, const char *name) { return !strcmp(name, "move") ? 41 : 0; }
API Analog SteamAPI_ISteamInput_GetAnalogActionData(void *self, uint64 controller, uint64 action) { return (Analog){9, 0.25f, -0.5f, action == 41}; }
API int SteamAPI_ISteamInput_GetAnalogActionOrigins(void *self, uint64 controller, uint64 set, uint64 action, int *out) { return 0; }
API const char *SteamAPI_ISteamInput_GetGlyphPNGForActionOrigin(void *self, int origin, int size, uint32 flags) { return origin == 4 && size == 1 ? "/glyphs/a.png" : 0; }
API const char *SteamAPI_ISteamInput_GetStringForActionOrigin(void *self, int origin) { return "A button"; }
API void SteamAPI_ISteamInput_TriggerVibration(void *self, uint64 controller, uint16 left, uint16 right) { rumble = left + right; CHECK(left == 65535 && right == 32767); }
API bool SteamAPI_ISteamInput_ShowBindingPanel(void *self, uint64 controller) { return controller == 77; }

// Workshop.

static char title[256], content[512], tags[256];
static uint64 subscribed = 1001;

#pragma pack(push, 4)
API uint64 SteamAPI_ISteamUGC_CreateQueryAllUGCRequestPage(void *self, int order, int type, uint32 creator, uint32 consumer, uint32 page) { CHECK(creator == 480 && consumer == 480 && page == 1); return 61; }
API bool SteamAPI_ISteamUGC_SetSearchText(void *self, uint64 query, const char *text) { return query == 61; }
API bool SteamAPI_ISteamUGC_AddRequiredTag(void *self, uint64 query, const char *tag) { return query == 61; }
API uint64 SteamAPI_ISteamUGC_SendQueryUGCRequest(void *self, uint64 query) {
	struct { uint64 query; int32 result; uint32 count, total; bool cached; char cursor[256]; } r = {query, OK, 1, 31};
	return finish(3401, &r, sizeof r);
}
API bool SteamAPI_ISteamUGC_GetQueryUGCResult(void *self, uint64 query, uint32 i, void *details) {
	struct {
		uint64 id; int32 result, type; uint32 creator, consumer;
		char title[129], description[8000];
		uint64 owner; uint32 created, updated, added; int32 visibility;
		bool banned, accepted, cut; char tags[1025];
		uint64 file, preview; char name[260]; int32 size, preview_size; char url[256];
		uint32 up, down; float score; uint32 children; uint64 total;
	} d = {1001, OK, 0, 480, 480, "Snow", "Cold.", ANA, 1700000000, 1700000100, .tags = "maps,winter", .up = 7, .down = 1, .score = 0.75f, .total = 12345};
	memcpy(details, &d, sizeof d);
	return i == 0;
}
API bool SteamAPI_ISteamUGC_ReleaseQueryUGCRequest(void *self, uint64 query) { return true; }
API uint64 SteamAPI_ISteamUGC_CreateItem(void *self, uint32 app, int type) {
	struct { int32 result; uint64 item; bool agreement; } r = {OK, 1002, true};
	CHECK(app == 480 && !type);
	return finish(3403, &r, sizeof r);
}
API uint64 SteamAPI_ISteamUGC_StartItemUpdate(void *self, uint32 app, uint64 item) { return item == 1002 ? 71 : ~0ull; }
API bool SteamAPI_ISteamUGC_SetItemTitle(void *self, uint64 update, const char *text) { strcpy(title, text); return strlen(text) < 129; }
API bool SteamAPI_ISteamUGC_SetItemDescription(void *self, uint64 update, const char *text) { return true; }
API bool SteamAPI_ISteamUGC_SetItemVisibility(void *self, uint64 update, int visibility) { return visibility == 2; }
API bool SteamAPI_ISteamUGC_SetItemTags(void *self, uint64 update, const void *list, bool admin) {
	const struct { const char **text; int32 count; } *t = list;
	tags[0] = 0;
	for (int i = 0; i < t->count; i++) strcat(tags, t->text[i]);
	return !admin;
}
API bool SteamAPI_ISteamUGC_SetItemContent(void *self, uint64 update, const char *folder) { strcpy(content, folder); return folder[0] == '/'; }
API bool SteamAPI_ISteamUGC_SetItemPreview(void *self, uint64 update, const char *file) { return file[0] == '/'; }
API uint64 SteamAPI_ISteamUGC_SubmitItemUpdate(void *self, uint64 update, const char *note) {
	struct { int32 result; bool agreement; uint64 item; } r = {strcmp(title, "Snow") || strcmp(tags, "mapswinter") || strcmp(note, "First") ? 8 : OK, false, 1002};
	return finish(3404, &r, sizeof r);
}
API int SteamAPI_ISteamUGC_GetItemUpdateProgress(void *self, uint64 update, uint64 *done, uint64 *total) { *done = 0, *total = 0; return 0; }
static uint64 subscribe(int id, uint64 item) {
	struct { int32 result; uint64 item; } r = {OK, item};
	return finish(id, &r, sizeof r);
}
API uint64 SteamAPI_ISteamUGC_SubscribeItem(void *self, uint64 item) { subscribed = item; return subscribe(1313, item); }
API uint64 SteamAPI_ISteamUGC_UnsubscribeItem(void *self, uint64 item) { subscribed = 0; return subscribe(1315, item); }
API uint32 SteamAPI_ISteamUGC_GetNumSubscribedItems(void *self, bool disabled) { return subscribed != 0; }
API uint32 SteamAPI_ISteamUGC_GetSubscribedItems(void *self, uint64 *out, uint32 max, bool disabled) { if (subscribed && max) out[0] = subscribed; return subscribed && max; }
API uint32 SteamAPI_ISteamUGC_GetItemState(void *self, uint64 item) { return (item == subscribed) | (item_folder[0] ? 4 : 0); }
API bool SteamAPI_ISteamUGC_GetItemInstallInfo(void *self, uint64 item, uint64 *size, char *folder, uint32 max, uint32 *time) {
	const char *at = strchr(item_folder, '@'); // time@folder
	if (!at) return false;
	*size = 99, *time = atoi(item_folder);
	snprintf(folder, max, "%s", at + 1);
	return true;
}
API bool SteamAPI_ISteamUGC_GetItemDownloadInfo(void *self, uint64 item, uint64 *done, uint64 *total) { *done = 5, *total = 10; return true; }
API bool SteamAPI_ISteamUGC_DownloadItem(void *self, uint64 item, bool now) {
	struct { uint32 app; uint64 item; int32 result; } r = {480, item, OK};
	push(1, 3406, &r, sizeof r);
	return true;
}

// Screenshots.

API uint32 SteamAPI_ISteamScreenshots_WriteScreenshot(void *self, void *rgb, uint32 size, int w, int h) {
	struct { uint32 shot; int32 result; } r = {1, OK};
	if (size != 3 * w * h || memcmp(rgb, "\x0a\x14\x1e", 3)) return 0;
	push(1, 2301, &r, sizeof r);
	return 1;
}
API void SteamAPI_ISteamScreenshots_TriggerScreenshot(void *self) { push(1, 2302, "", 1); }
API void SteamAPI_ISteamScreenshots_HookScreenshots(void *self, bool hook) {}

// Game server.

static bool server_on;

API int SteamInternal_GameServer_Init_V2(uint32 ip, uint16 port, uint16 query, int mode, const char *version, const char *interfaces, char *error) {
	int n = 0;
	for (const char *s = interfaces; *s; s += strlen(s) + 1) n++;
	if (ip != 0x7f000001 || port != 27015 || query != 27016 || mode != 2 || strcmp(version, "1.2.0.0") || n != 10) {
		strcpy(error, "wrong arguments");
		return 1;
	}
	owner[2] = pthread_self();
	return 0;
}
API void SteamGameServer_Shutdown(void) {}
API int32 SteamGameServer_GetHSteamPipe(void) { return 2; }
API void SteamAPI_ISteamGameServer_SetProduct(void *self, const char *text) { SELF(server); }
API void SteamAPI_ISteamGameServer_SetModDir(void *self, const char *text) {}
API void SteamAPI_ISteamGameServer_SetGameDescription(void *self, const char *text) {}
API void SteamAPI_ISteamGameServer_SetDedicatedServer(void *self, bool dedicated) { CHECK(!server_on); }
API void SteamAPI_ISteamGameServer_LogOn(void *self, const char *token) { CHECK(!strcmp(token, "secret")); server_on = true; push(2, 101, "", 1); }
API void SteamAPI_ISteamGameServer_LogOnAnonymous(void *self) { server_on = true; push(2, 101, "", 1); }
API void SteamAPI_ISteamGameServer_LogOff(void *self) { server_on = false; }
API bool SteamAPI_ISteamGameServer_BLoggedOn(void *self) { return server_on; }
API uint64 SteamAPI_ISteamGameServer_GetSteamID(void *self) { return SERVER; }
API void SteamAPI_ISteamGameServer_SetMaxPlayerCount(void *self, int n) { CHECK(n == 8); }
API void SteamAPI_ISteamGameServer_SetServerName(void *self, const char *text) { CHECK(!strcmp(text, "Harbor")); }
API void SteamAPI_ISteamGameServer_SetMapName(void *self, const char *text) {}
API void SteamAPI_ISteamGameServer_SetPasswordProtected(void *self, bool on) {}
API void SteamAPI_ISteamGameServer_SetGameTags(void *self, const char *text) {}
API void SteamAPI_ISteamGameServer_SetAdvertiseServerActive(void *self, bool on) { CHECK(on); }
API int SteamAPI_ISteamGameServer_BeginAuthSession(void *self, const void *data, int size, uint64 user) { return begin(2, data, size, user); }
API void SteamAPI_ISteamGameServer_EndAuthSession(void *self, uint64 user) {}
