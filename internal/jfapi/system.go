package jfapi

import (
	_ "embed"
	"errors"
	"net/http"
	"runtime"
	"time"

	"github.com/Aryan-mor/kino/internal/front"
)

const (
	// serverVersion is the Jellyfin release whose API Kino speaks. Apps refuse versions they do
	// not know, so this is not Kino's own version.
	serverVersion = "10.11.11"
	// ServerName is what apps show as the name of this server.
	ServerName = "Kino"
	// productName is how apps recognize a Jellyfin server. The Android TV app refuses every other name.
	productName = "Jellyfin Server"
	// maxBitrateTest is the most a client gets when it measures its connection.
	maxBitrateTest = 10_000_000
)

//go:embed landing.html
var landing []byte

type publicInfo struct {
	LocalAddress    string `json:"LocalAddress"`
	ServerName      string `json:"ServerName"`
	Version         string `json:"Version"`
	ProductName     string `json:"ProductName"`
	OperatingSystem string `json:"OperatingSystem"`
	ID              string `json:"Id"`
	Startup         bool   `json:"StartupWizardCompleted"`
}

type systemInfo struct {
	publicInfo
	OperatingSystemName    string     `json:"OperatingSystemDisplayName"`
	PackageName            string     `json:"PackageName"`
	HasPendingRestart      bool       `json:"HasPendingRestart"`
	IsShuttingDown         bool       `json:"IsShuttingDown"`
	SupportsLibraryMonitor bool       `json:"SupportsLibraryMonitor"`
	WebSocketPort          int        `json:"WebSocketPortNumber"`
	CompletedInstallations []struct{} `json:"CompletedInstallations"`
	CanSelfRestart         bool       `json:"CanSelfRestart"`
	CanLaunchWebBrowser    bool       `json:"CanLaunchWebBrowser"`
	HasUpdateAvailable     bool       `json:"HasUpdateAvailable"`
	EncoderLocation        string     `json:"EncoderLocation"`
	SystemArchitecture     string     `json:"SystemArchitecture"`
}

func (s *Server) publicInfo(r *http.Request) publicInfo {
	return publicInfo{
		LocalAddress: front.ClientBase(r), ServerName: ServerName, Version: serverVersion, ProductName: productName,
		OperatingSystem: runtime.GOOS, ID: s.id, Startup: true,
	}
}

func (s *Server) handlePublicInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.publicInfo(r))
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	architecture := "X64"
	if runtime.GOARCH == "arm64" {
		architecture = "Arm64"
	}
	writeJSON(w, systemInfo{
		publicInfo: s.publicInfo(r), OperatingSystemName: runtime.GOOS, CompletedInstallations: []struct{}{},
		EncoderLocation: "NotFound", SystemArchitecture: architecture,
	})
}

func handleBranding(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"LoginDisclaimer": "", "CustomCss": "", "SplashscreenEnabled": false})
}

// userDTO is Jellyfin's UserDto.
func (s *Server) userDTO(u User) map[string]any {
	return map[string]any{
		"Name": u.Name, "ServerId": s.id, "Id": u.ID, "HasPassword": true, "HasConfiguredPassword": true,
		"HasConfiguredEasyPassword": false, "EnableAutoLogin": false,
		"Configuration": map[string]any{
			"PlayDefaultAudioTrack": true, "SubtitleLanguagePreference": iso3(firstOf(s.opts.Languages...)), "DisplayMissingEpisodes": false,
			"GroupedFolders": []string{}, "SubtitleMode": "Default", "DisplayCollectionsView": false,
			"EnableLocalPassword": false, "OrderedViews": []string{}, "LatestItemsExcludes": []string{},
			"MyMediaExcludes": []string{}, "HidePlayedInLatest": false, "RememberAudioSelections": true,
			"RememberSubtitleSelections": true, "EnableNextEpisodeAutoPlay": true,
		},
		"Policy": map[string]any{
			"IsAdministrator": u.Admin, "IsHidden": false, "EnableCollectionManagement": u.Admin,
			"EnableSubtitleManagement": false, "EnableLyricManagement": false, "IsDisabled": false,
			"BlockedTags": []string{}, "AllowedTags": []string{}, "EnableUserPreferenceAccess": true,
			"AccessSchedules": []string{}, "BlockUnratedItems": []string{}, "EnableRemoteControlOfOtherUsers": false,
			"EnableSharedDeviceControl": false, "EnableRemoteAccess": true, "EnableLiveTvManagement": false,
			"EnableLiveTvAccess": false, "EnableMediaPlayback": true, "EnableAudioPlaybackTranscoding": false,
			"EnableVideoPlaybackTranscoding": false, "EnablePlaybackRemuxing": false,
			"ForceRemoteSourceTranscoding": false, "EnableContentDeletion": false,
			"EnableContentDeletionFromFolders": []string{}, "EnableContentDownloading": true,
			"EnableSyncTranscoding": false, "EnableMediaConversion": false, "EnabledDevices": []string{},
			"EnableAllDevices": true, "EnabledChannels": []string{}, "EnableAllChannels": false,
			"EnabledFolders": []string{}, "EnableAllFolders": true, "InvalidLoginAttemptCount": 0,
			"LoginAttemptsBeforeLockout": -1, "MaxActiveSessions": 0, "EnablePublicSharing": false,
			"BlockedMediaFolders": []string{}, "BlockedChannels": []string{}, "RemoteClientBitrateLimit": 0,
			"AuthenticationProviderId": "Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider",
			"PasswordResetProviderId":  "Jellyfin.Server.Implementations.Users.DefaultPasswordResetProvider",
			"SyncPlayAccess":           createsAndJoins,
		},
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"Username"`
		Password string `json:"Pw"`
	}
	if err := readBody(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	device := deviceOf(r)
	user, token, err := s.SignIn(r, body.Username, body.Password, device)
	switch {
	case errors.Is(err, ErrLocked):
		w.Header().Set("Retry-After", itoa(int(lockout.Seconds())))
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	case errors.Is(err, ErrBadLogin):
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	s.writeLogin(w, user, token, device)
}

// writeLogin sends Jellyfin's AuthenticationResult.
func (s *Server) writeLogin(w http.ResponseWriter, u User, token string, d Device) {
	writeJSON(w, map[string]any{
		"User": s.userDTO(u), "AccessToken": token, "ServerId": s.id, "SessionInfo": s.sessionDTO(u, d),
	})
}

// sessionDTO is Jellyfin's SessionInfoDto.
func (s *Server) sessionDTO(u User, d Device) map[string]any {
	now := jsonTime(time.Now())
	return map[string]any{
		"PlayState": map[string]any{
			"CanSeek": false, "IsPaused": false, "IsMuted": false, "RepeatMode": "RepeatNone", "PlaybackOrder": "Default",
		},
		"AdditionalUsers": []string{}, "PlayableMediaTypes": []string{}, "Id": s.lib.id("session:" + u.ID + "/" + d.ID),
		"UserId": u.ID, "UserName": u.Name, "Client": d.Client, "LastActivityDate": now, "LastPlaybackCheckIn": now,
		"DeviceName": d.Name, "DeviceId": d.ID, "ApplicationVersion": d.Version, "IsActive": true,
		"SupportsMediaControl": false, "SupportsRemoteControl": false, "NowPlayingQueue": []string{},
		"NowPlayingQueueFullItems": []string{}, "HasCustomDeviceName": false, "ServerId": s.id,
		"SupportedCommands": []string{},
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := sessionOf(r).Token
	if err := s.store.RevokeToken(r.Context(), token); err != nil {
		s.fail(w, err)
		return
	}
	s.together.Drop(token)
	w.WriteHeader(http.StatusNoContent)
}

// handleUsers lists the accounts for the sign-in page of an app.
func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.Users(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, s.userDTO(u))
	}
	writeJSON(w, out)
}

// handlePublicUsers names the accounts, and nothing else about them.
func (s *Server) handlePublicUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.Users(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, map[string]any{
			"Name": u.Name, "ServerId": s.id, "Id": u.ID, "HasPassword": true, "HasConfiguredPassword": true,
			"HasConfiguredEasyPassword": false,
		})
	}
	writeJSON(w, out)
}

func (s *Server) handleUser(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.Users(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	id := viewer(r)
	for _, u := range users {
		if u.ID == id {
			writeJSON(w, s.userDTO(u))
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	me := sessionOf(r)
	writeJSON(w, []map[string]any{s.sessionDTO(me.User, me.Device)})
}

func handleDisplayPreferences(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"Id": r.PathValue("id"), "SortBy": "SortName", "RememberIndexing": false, "PrimaryImageHeight": 250,
		"PrimaryImageWidth": 250, "CustomPrefs": map[string]string{}, "ScrollDirection": "Horizontal", "ShowBackdrop": true,
		"RememberSorting": false, "SortOrder": "Ascending", "ShowSidebar": false, "Client": queryOf(r).get("client"),
	})
}

func (s *Server) handleEndpoint(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]bool{"IsLocal": true, "IsInNetwork": true})
}

func handleBitrateTest(w http.ResponseWriter, r *http.Request) {
	size := min(queryOf(r).number("size", 100_000), maxBitrateTest)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", itoa(size))
	_, _ = w.Write(make([]byte, size))
}

func handleLanding(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(landing)
}

// answer returns a handler that always sends the same JSON.
func answer(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, v) }
}

func noContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
