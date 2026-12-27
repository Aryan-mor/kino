// Package panel is the API the desktop app uses for a service that is already running. It edits the
// Telegram settings and reports what the service does.
package panel

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"

	"github.com/Aryan-mor/kino/internal/access"
	"github.com/Aryan-mor/kino/internal/botinbox"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/version"
)

// LiveBot is one bot the running service already connected.
type LiveBot struct {
	ID           int64
	Name         string
	OK           bool
	Admin        bool
	Error        string
	ChannelTitle string
	BotTalk      string
	Inline       string
	Counters     *Counters
}

// Counters is the work one bot has done since the service started.
type Counters struct {
	Reads         int64 `json:"reads"`
	ReadBytes     int64 `json:"read_bytes"`
	Writes        int64 `json:"writes"`
	Failures      int64 `json:"failures"`
	Floods        int64 `json:"floods"`
	Running       int   `json:"running"`
	LastUnix      int64 `json:"last,omitempty"`
	WaitUntilUnix int64 `json:"wait_until,omitempty"`
}

// Options wires the page to the running service.
type Options struct {
	// Code is the same secret as the setup. The port is shared, so the API must not be open.
	Code string
	// Session gives the code to the desktop app on this computer. It may be nil.
	Session http.HandlerFunc
	// EnvPath is the settings file the page writes.
	EnvPath string
	// Verify tries a set of bots against Telegram before anything is saved.
	Verify setup.Verifier
	// Bots reports the connections already open. It may be nil.
	Bots func() []LiveBot
	// URLs are the addresses printed at startup. It may be nil.
	URLs func() []string
	// SameChannel refuses a different channel once the library has files, because the .strm
	// files would then point at the wrong messages. Nil allows any channel.
	SameChannel func(channel int64) error
	// Seerr is true when it is served on this gateway.
	Seerr bool
	// Accounts lists how to sign in to each app that runs here. It may be nil.
	Accounts func() []Account
	// Pace reports the default upload pace of the Telegram accounts. Nil leaves it out.
	Pace func(context.Context) (any, error)
	// AccountDo runs one account action: login, logout or pace.
	AccountDo func(r *http.Request, action string, body map[string]any) (any, error)
	// Local reports the videos already on this computer. Nil hides the Local files tab.
	Local func(context.Context) (any, error)
	// LocalDo runs one action of that tab: scan, folder, upload, cancel, delete or delete_synced.
	LocalDo func(r *http.Request, action string, body map[string]any) (any, error)
	// Home reports the personal Home Videos and Photos library. Nil hides that tab.
	Home func(context.Context) (any, error)
	// HomeDo runs folder or sync. The channel itself is saved by the panel.
	HomeDo func(r *http.Request, action string, body map[string]any) (any, error)
	// Sessions lists the signed-in Telegram accounts. Nil hides the account tab.
	Sessions func() any
	// Starting reports that an empty account list is not final yet. The page waits.
	Starting func() bool
	// Sources reports the Telegram channels that videos are copied from. Nil hides that tab.
	Sources func(context.Context) (any, error)
	// SourceDo runs one action of that tab: add, remove, pause, settings, check or rescan.
	SourceDo func(r *http.Request, action string, body map[string]any) (any, error)
	// Mirrors lists the channels that receive part of the main channel. Nil hides that list.
	Mirrors func(context.Context) (any, error)
	// MirrorDo runs add, save or remove for a mirror channel.
	MirrorDo func(r *http.Request, action string, body map[string]any) (any, error)
	// SubtitleChannel reports the public channel subtitles are shared in. Nil hides that card.
	SubtitleChannel func(context.Context) (any, error)
	// SubtitleChannelDo runs create or remove for it.
	SubtitleChannelDo func(r *http.Request, action string, body map[string]any) (any, error)
	// Forum reports the shared-library switch, its key and the trust list. Nil hides that card.
	Forum func(context.Context) (any, error)
	// ForumDo runs group, originals, subtitles, trust_add or trust_remove.
	ForumDo func(r *http.Request, action string, body map[string]any) (any, error)
	// MirrorCreate starts a background job that makes a mirror channel. Nil hides that action.
	MirrorCreate func(r *http.Request, body map[string]any) (any, error)
	// ShareDo lets another Telegram account use the library, or moves this installation to one.
	ShareDo func(r *http.Request, action string, body map[string]any) (any, error)
	// BotCreate starts a background job. action is "create" or "reuse".
	BotCreate func(r *http.Request, action string, body map[string]any) (any, error)
	// BotMode turns on one @BotFather switch of a listed bot. It may be nil.
	BotMode func(r *http.Request, id int64, mode string) error
	// MakeBotAdmin makes a bot an admin of the channel with a signed-in account. Nil means no
	// account can do it, so the page does not offer it.
	MakeBotAdmin func(ctx context.Context, channel int64, username string) error
	// OnBotAdded is called after a bot token is manually added so background setup (e.g. /setinline) can run.
	OnBotAdded func(usernames []string)
	// StartJob runs work in the background as the current job. Nil runs it inside the request.
	StartJob func(kind string, work func(context.Context, Step) (any, error)) error
	// Job is the latest create job. Nil means none has been wired.
	Job func() JobView
	// Restart starts the program again so new settings apply. Nil means the button is not available.
	Restart func() error
	// ApplyUpdate downloads the newest release for this channel and replaces the program.
	// Nil means the install button is not available. The caller starts the new program.
	ApplyUpdate func(context.Context) error
	// AutoFilter serves the auto-add filter under /panel. It may be nil.
	AutoFilter setup.Mounter
	// Requests serves the request queue and the connection details of the built-in media server
	// under /panel. Nil means an external media server is used.
	Requests setup.Mounter
	// Logs lists one page of what an account or a bot did. kind is "account" or "bot".
	Logs func(kind string, actorID int64, page, limit int) (any, int, error)
	// Totals reports what each bot and account has done so far, keyed "bot:<id>" or "account:<id>".
	// The panel samples it for the activity chart. Nil leaves the chart empty.
	Totals func() map[string]Total
	// Paused reports that automatic bot and account work is stopped.
	Paused func() bool
	// SetPaused pauses or resumes that work. Nil hides the switch.
	SetPaused func(bool) error
}

// ErrBusy means a create job is already running.
var ErrBusy = errors.New("this is already running")

// Step records one line of a background job. state is "wait", "ok" or "bad".
type Step func(text, state string)

// JobLine is one line the page shows while a channel or a bot is being created.
type JobLine struct {
	Text  string `json:"text"`
	State string `json:"state"`
}

// JobView is the latest create job.
type JobView struct {
	// Kind is set for a job that only one section of the page shows.
	Kind     string    `json:"kind,omitempty"`
	Running  bool      `json:"running"`
	Progress []JobLine `json:"progress"`
	Error    string    `json:"error,omitempty"`
	Restart  bool      `json:"restart,omitempty"`
	Result   any       `json:"result,omitempty"`
	Owned    any       `json:"owned,omitempty"`
}

// New serves /panel and /panel/.
func New(o Options) http.Handler {
	p := &panel{o: o}
	if o.Totals != nil {
		p.series = newSampler(o.Totals)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /panel", access.Page)
	if o.Session != nil {
		mux.HandleFunc("GET "+access.SessionPath, o.Session)
	}
	mux.HandleFunc("GET /panel/state", p.guard(p.handleState))
	mux.HandleFunc("POST /panel/settings", p.guard(p.handleSettings))
	mux.HandleFunc("POST /panel/ui-language", p.guard(p.handleUILanguage))
	mux.HandleFunc("POST /panel/bots", p.guard(p.handleBots))
	mux.HandleFunc("POST /panel/bots/mode", p.guard(p.handleBotMode))
	mux.HandleFunc("POST /panel/accounts/login", p.guard(p.handleAccountLogin))
	mux.HandleFunc("POST /panel/accounts/logout", p.guard(p.handleAccountLogout))
	mux.HandleFunc("POST /panel/accounts/pace", p.guard(p.handleAccountPace))
	mux.HandleFunc("GET /panel/local", p.guard(p.handleLocal))
	mux.HandleFunc("POST /panel/local/{action}", p.guard(p.handleLocalAction))
	mux.HandleFunc("GET /panel/home", p.guard(p.handleHome))
	mux.HandleFunc("POST /panel/home/channel", p.guard(p.handleHomeChannel))
	mux.HandleFunc("POST /panel/home/{action}", p.guard(p.handleHomeAction))
	mux.HandleFunc("GET /panel/sources", p.guard(p.handleSources))
	mux.HandleFunc("POST /panel/sources/{action}", p.guard(p.handleSourceAction))
	mux.HandleFunc("POST /panel/mirrors/create", p.guard(p.handleMirrorCreate))
	mux.HandleFunc("POST /panel/mirrors/{action}", p.guard(p.handleMirrorAction))
	mux.HandleFunc("POST /panel/bots/create", p.guard(p.handleBotJob("create")))
	mux.HandleFunc("POST /panel/bots/reuse", p.guard(p.handleBotJob("reuse")))
	mux.HandleFunc("GET /panel/jobs", p.guard(p.handleJobs))
	mux.HandleFunc("GET /panel/activity", p.guard(p.handleActivity))
	mux.HandleFunc("GET /panel/series", p.guard(p.handleSeries))
	mux.HandleFunc("POST /panel/forum/{action}", p.guard(p.handleForumAction))
	mux.HandleFunc("POST /panel/subtitle-channel/{action}", p.guard(p.handleSubtitleChannel))
	mux.HandleFunc("POST /panel/share/{action}", p.guard(p.handleShareAction))
	mux.HandleFunc("POST /panel/search", p.guard(p.handleSearch))
	mux.HandleFunc("POST /panel/auto-update", p.guard(p.handleAutoUpdate))
	mux.HandleFunc("POST /panel/index-quality", p.guard(p.handleIndexQuality))
	mux.HandleFunc("POST /panel/senders", p.guard(p.handleSenders))
	mux.HandleFunc("POST /panel/restart", p.guard(p.handleRestart))
	mux.HandleFunc("POST /panel/automation", p.guard(p.handleAutomation))
	mux.HandleFunc("GET /panel/update", p.guard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, version.Check(r.Context()))
	}))
	mux.HandleFunc("POST /panel/update", p.guard(p.handleUpdate))
	if o.AutoFilter != nil {
		o.AutoFilter.Mount(mux, "/panel", p.guard)
	}
	if o.Requests != nil {
		o.Requests.Mount(mux, "/panel", p.guard)
	} else {
		mux.HandleFunc("GET /panel/kino-info", p.guard(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]bool{"standalone": false})
		}))
	}
	return mux
}

type panel struct {
	o      Options
	series *sampler
}

func (p *panel) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if subtle.ConstantTimeCompare([]byte(code), []byte(p.o.Code)) != 1 {
			http.Error(w, "The code is not right. Open the desktop app on the computer where the service runs.", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (p *panel) handleActivity(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "account" && kind != "bot" && kind != "all" {
		writeError(w, http.StatusBadRequest, "pick an account or a bot")
		return
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if kind == "all" {
		id = -1 // the live log has no single actor
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const limit = 40
	if p.o.Logs == nil || id == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "total": 0, "page": 1, "pages": 1})
		return
	}
	items, total, err := p.o.Logs(kind, id, page, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pages := 1
	if total > 0 {
		pages = (total + limit - 1) / limit
	}
	if items == nil {
		items = []any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pages": pages})
}

type address struct {
	URL  string `json:"url"`
	Away bool   `json:"away"`
}

// Account is how to sign in to one app. An empty User means the app uses an account the person already has.
type Account struct {
	App      string `json:"app"`
	Path     string `json:"path"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	Note     string `json:"note,omitempty"`
}

type botView struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Hint      string    `json:"hint"`
	OK        bool      `json:"ok"`
	Admin     bool      `json:"admin"`
	Connected bool      `json:"connected"`
	Error     string    `json:"error,omitempty"`
	BotTalk   string    `json:"bot_talk,omitempty"`
	Inline    string    `json:"inline,omitempty"`
	Counters  *Counters `json:"counters,omitempty"`
}

type state struct {
	APIID          int       `json:"api_id,omitempty"`
	DefaultAPI     bool      `json:"default_api,omitempty"`
	ChannelID      int64     `json:"channel_id"`
	ChannelTitle   string    `json:"channel_title,omitempty"`
	Language       string    `json:"language"`
	UILanguage     string    `json:"ui_language,omitempty"`
	SubDLSet       bool      `json:"subdl_set"`
	OpenSubsSet    bool      `json:"opensubtitles_set"`
	GeminiSet      bool      `json:"gemini_set"`
	Bots           []botView `json:"bots"`
	Addresses      []address `json:"addresses"`
	Seerr          bool      `json:"seerr"`
	Pace           any       `json:"pace,omitempty"`
	TelegramSearch bool      `json:"telegram_search"`
	AutoUpdate     bool      `json:"auto_update"`
	IndexQualities []string  `json:"index_qualities,omitempty"`
	IndexSkipCam   bool      `json:"index_skip_cam"`
	Senders        []string  `json:"senders"`
	Mirrors        any       `json:"mirrors,omitempty"`
	Local          bool      `json:"local"`
	Sources        bool      `json:"sources"`
	Telegram       any       `json:"telegram,omitempty"`
	Accounts       []Account `json:"accounts"`
	Starting       bool      `json:"starting,omitempty"`
	Forum          any       `json:"forum,omitempty"`
	// SubtitleChannel is the public channel of this installation for shared subtitles.
	SubtitleChannel any  `json:"subtitle_channel,omitempty"`
	Paused          bool `json:"paused"`
}

func (p *panel) handleUILanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	code, ok := config.NormalizeUILanguage(body.Language)
	if !ok {
		writeError(w, http.StatusBadRequest, "pick a language from the list")
		return
	}
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"UI_LANGUAGE": code}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "language": code})
}

func (p *panel) handleSearch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"TELEGRAM_SEARCH": strconv.FormatBool(*body.On)}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *panel) handleAutoUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"AUTO_UPDATE": strconv.FormatBool(*body.On)}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *panel) handleIndexQuality(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Qualities []string `json:"qualities"`
		SkipCam   *bool    `json:"skip_cam"`
		SkipCamCC *bool    `json:"skipCam"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	picked, err := indexqual.Clean(body.Qualities)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updates := map[string]string{indexqual.Key: picked.Env()}
	skip := body.SkipCam
	if skip == nil {
		skip = body.SkipCamCC
	}
	if skip != nil {
		picked.SkipCAM = *skip
		updates[indexqual.SkipCAMKey] = strconv.FormatBool(*skip)
	}
	if err := setup.UpdateEnv(p.o.EnvPath, updates); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := map[string]any{"ok": true, "qualities": picked.IDs()}
	if skip != nil {
		resp["skip_cam"] = *skip
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleSenders saves who may send videos to the bots, besides the signed-in accounts.
func (p *panel) handleSenders(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Senders []string `json:"senders"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	senders, err := botinbox.CleanSenders(body.Senders)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{botinbox.AllowKey: senders.Env()}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "senders": senders})
}

func (p *panel) handleState(w http.ResponseWriter, r *http.Request) {
	s, err := p.snapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p.o.Pace != nil {
		if d, err := p.o.Pace(r.Context()); err == nil {
			s.Pace = d
		}
	}
	if p.o.Mirrors != nil {
		list, err := p.o.Mirrors(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.Mirrors = list
	}
	if p.o.SubtitleChannel != nil {
		view, err := p.o.SubtitleChannel(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.SubtitleChannel = view
	}
	if p.o.Forum != nil {
		view, err := p.o.Forum(r.Context())
		if err != nil {
			s.Forum = map[string]any{"error": err.Error()}
		} else {
			s.Forum = view
		}
	}
	writeJSON(w, http.StatusOK, s)
}

func (p *panel) handleForumAction(w http.ResponseWriter, r *http.Request) {
	if p.o.ForumDo == nil {
		writeError(w, http.StatusNotFound, "the shared library is not available")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err.Error() != "EOF" {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	out, err := p.o.ForumDo(r, r.PathValue("action"), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleShareAction(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Share the library from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	if p.o.ShareDo == nil {
		writeError(w, http.StatusNotFound, "sharing the library is not available")
		return
	}
	body := readBody(w, r)
	if body == nil {
		return
	}
	out, err := p.o.ShareDo(r, r.PathValue("action"), body)
	writeJob(w, out, err)
}

func (p *panel) handleAccountLogin(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Sign in to a Telegram account from this computer or over Tailscale. The panel is plain HTTP, and this step gives full access to the account.")
		return
	}
	p.accountAction(w, r, "login")
}

func (p *panel) handleAccountLogout(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Sign out of a Telegram account from this computer or over Tailscale.")
		return
	}
	p.accountAction(w, r, "logout")
}

func (p *panel) handleAccountPace(w http.ResponseWriter, r *http.Request) {
	p.accountAction(w, r, "pace")
}

func (p *panel) accountAction(w http.ResponseWriter, r *http.Request, action string) {
	if p.o.AccountDo == nil {
		writeError(w, http.StatusNotFound, "Telegram accounts are not available")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	out, err := p.o.AccountDo(r, action, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleHome(w http.ResponseWriter, r *http.Request) {
	if p.o.Home == nil {
		writeError(w, http.StatusNotFound, "the personal library is not available")
		return
	}
	out, err := p.o.Home(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleHomeChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Channel string `json:"channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	cur, err := readFile(p.o.EnvPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var id int64
	if strings.TrimSpace(body.Channel) != "" {
		id, err = config.ParseChannelID(body.Channel)
		if err != nil {
			writeError(w, http.StatusBadRequest, "the channel must be a link to one of its messages, or its id")
			return
		}
		if id == cur.channel {
			writeError(w, http.StatusBadRequest, "that is the main channel")
			return
		}
	}
	value := ""
	if id != 0 {
		value = fmt.Sprint(id)
	}
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"HOME_CHANNEL_ID": value}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
}

func (p *panel) handleHomeAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if p.o.HomeDo == nil || (action != "folder" && action != "sync") {
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && action != "sync" {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if body == nil {
		body = map[string]any{}
	}
	out, err := p.o.HomeDo(r, action, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleLocal(w http.ResponseWriter, r *http.Request) {
	if p.o.Local == nil {
		writeError(w, http.StatusNotFound, "local files are not available")
		return
	}
	out, err := p.o.Local(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// localActions are the only things the Local files tab can ask for.
var localActions = map[string]bool{"scan": true, "folder": true, "upload": true, "cancel": true, "delete": true, "delete_synced": true}

func (p *panel) handleLocalAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if p.o.LocalDo == nil || !localActions[action] {
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	// Choosing which folders of this computer the panel may read is limited to this computer or
	// Tailscale, like signing in to an account: the panel is plain HTTP.
	if action == "folder" && !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Choose folders from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = map[string]any{}
	}
	out, err := p.o.LocalDo(r, action, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleSources(w http.ResponseWriter, r *http.Request) {
	if p.o.Sources == nil {
		writeError(w, http.StatusNotFound, "channel sources are not available")
		return
	}
	out, err := p.o.Sources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// sourceActions are the only things the Channels tab can ask for.
var sourceActions = map[string]bool{
	"add": true, "remove": true, "pause": true, "strict": true, "settings": true, "check": true, "rescan": true,
	"news": true, "news_add": true, "news_remove": true, "news_pause": true,
	"news_account": true, "news_settings": true,
	"discover": true, "discover_add": true,
}

func (p *panel) handleSourceAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if p.o.SourceDo == nil || !sourceActions[action] {
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = map[string]any{}
	}
	out, err := p.o.SourceDo(r, action, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

var mirrorActions = map[string]bool{
	"add": true, "save": true, "remove": true, "visibility": true, "admin": true,
	"check": true,
}

func (p *panel) handleMirrorCreate(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Create a channel from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	p.runJob(w, r, p.o.MirrorCreate)
}

func (p *panel) handleBotJob(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !setup.TrustedClient(r) {
			writeError(w, http.StatusForbidden, "Create a bot from this computer or over Tailscale. The panel is plain HTTP.")
			return
		}
		if p.o.BotCreate == nil {
			writeError(w, http.StatusNotFound, "creating a bot is not available")
			return
		}
		body := readBody(w, r)
		if body == nil {
			return
		}
		out, err := p.o.BotCreate(r, action, body)
		writeJob(w, out, err)
	}
}

func (p *panel) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Install an update from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	if p.o.ApplyUpdate == nil {
		writeError(w, http.StatusNotFound, "installing an update is not available")
		return
	}
	if err := p.o.ApplyUpdate(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func (p *panel) handleRestart(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Restart from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	if p.o.Restart == nil {
		writeError(w, http.StatusNotFound, "restart is not available")
		return
	}
	if err := p.o.Restart(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *panel) handleAutomation(w http.ResponseWriter, r *http.Request) {
	if p.o.SetPaused == nil {
		writeError(w, http.StatusNotFound, "pause is not available")
		return
	}
	var body struct {
		Paused bool `json:"paused"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := p.o.SetPaused(body.Paused); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paused": body.Paused})
}

func (p *panel) handleJobs(w http.ResponseWriter, _ *http.Request) {
	if p.o.Job == nil {
		writeJSON(w, http.StatusOK, JobView{Progress: []JobLine{}})
		return
	}
	writeJSON(w, http.StatusOK, p.o.Job())
}

func (p *panel) runJob(w http.ResponseWriter, r *http.Request, fn func(*http.Request, map[string]any) (any, error)) {
	if fn == nil {
		writeError(w, http.StatusNotFound, "that action is not available")
		return
	}
	body := readBody(w, r)
	if body == nil {
		return
	}
	out, err := fn(r, body)
	writeJob(w, out, err)
}

func readBody(w http.ResponseWriter, r *http.Request) map[string]any {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return nil
	}
	if body == nil {
		body = map[string]any{}
	}
	return body
}

func writeJob(w http.ResponseWriter, out any, err error) {
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, ErrBusy) {
			code = http.StatusConflict
		}
		writeError(w, code, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *panel) handleSubtitleChannel(w http.ResponseWriter, r *http.Request) {
	if !setup.TrustedClient(r) {
		writeError(w, http.StatusForbidden, "Change a channel from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	if p.o.SubtitleChannelDo == nil {
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	body := readBody(w, r)
	if body == nil {
		return
	}
	out, err := p.o.SubtitleChannelDo(r, r.PathValue("action"), body)
	writeJob(w, out, err)
}

func (p *panel) handleMirrorAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action == "visibility" || action == "admin" {
		if !setup.TrustedClient(r) {
			writeError(w, http.StatusForbidden, "Change a channel from this computer or over Tailscale. The panel is plain HTTP.")
			return
		}
	}
	if p.o.MirrorDo == nil || !mirrorActions[action] {
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = map[string]any{}
	}
	out, err := p.o.MirrorDo(r, action, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

// Pointer fields stay unchanged when the tab that owns them does not send them.
type settingsBody struct {
	APIID    *string `json:"api_id"`
	APIHash  *string `json:"api_hash"`
	Channel  *string `json:"channel"`
	Language *string `json:"language"`
	SubDL    *string `json:"subdl"`
	OpenSubs *string `json:"opensubtitles"`
	Gemini   *string `json:"gemini"`
}

func (p *panel) handleSettings(w http.ResponseWriter, r *http.Request) {
	var body settingsBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	cur, err := readFile(p.o.EnvPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	apiID := cur.apiID
	idSet := body.APIID != nil && strings.TrimSpace(*body.APIID) != ""
	if idSet {
		if _, err := fmt.Sscan(strings.TrimSpace(*body.APIID), &apiID); err != nil || apiID <= 0 {
			writeError(w, http.StatusBadRequest, "api_id must be the number from my.telegram.org")
			return
		}
	}
	hash := cur.hash
	hashSet := body.APIHash != nil && strings.TrimSpace(*body.APIHash) != ""
	if hashSet {
		hash = strings.TrimSpace(*body.APIHash)
	}
	// A half-filled form would keep one half of the built-in pair. Both parts have to change together.
	if defID, defHash, ok := config.DefaultAPI(); ok && cur.apiID == defID && cur.hash == defHash && idSet != hashSet {
		writeError(w, http.StatusBadRequest, "enter both an API ID and an API hash to replace the default")
		return
	}
	channel := cur.channel
	if body.Channel != nil && strings.TrimSpace(*body.Channel) != "" {
		channel, err = config.ParseChannelID(*body.Channel)
		if err != nil {
			writeError(w, http.StatusBadRequest, "the channel must be a link to one of its messages, or its id")
			return
		}
	}
	if channel != cur.channel && p.o.SameChannel != nil {
		if err := p.o.SameChannel(channel); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	language := cur.language
	if body.Language != nil && strings.TrimSpace(*body.Language) != cur.language {
		language = ""
		if raw := strings.TrimSpace(*body.Language); raw != "" {
			codes, err := lang.List(raw)
			if err != nil || len(codes) == 0 {
				writeError(w, http.StatusBadRequest, "pick a subtitle language from the list")
				return
			}
			language = strings.Join(codes, ",")
		}
	}
	if body.Gemini != nil {
		key := strings.TrimSpace(*body.Gemini)
		if key != "" && (strings.ContainsAny(key, " \t") || len(key) < 20 || len(key) > 200) {
			writeError(w, http.StatusBadRequest, "the Gemini key does not look right")
			return
		}
	}
	if err := checkSubtitleKeys(r.Context(), body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A language or key change must not open a second bot pool and scan the channel.
	// That check is what hangs the save while the bots are in a flood wait, and the
	// keys are written only after it returns, so the page sits there with no error.
	if apiID != cur.apiID || hash != cur.hash || channel != cur.channel {
		if _, err := p.commit(r, apiID, hash, channel, language, cur.tokens); err != nil {
			writePanelError(w, err)
			return
		}
	} else if language != cur.language {
		if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"SUBTITLE_LANGUAGE": language}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	keys := map[string]string{}
	if body.SubDL != nil {
		keys["SUBDL_API_KEYS"] = strings.TrimSpace(*body.SubDL)
	}
	if body.OpenSubs != nil {
		keys["OPENSUBTITLES_API_KEY"] = strings.TrimSpace(*body.OpenSubs)
	}
	if body.Gemini != nil {
		keys["GEMINI_API_KEY"] = strings.TrimSpace(*body.Gemini)
	}
	if len(keys) > 0 {
		if err := setup.UpdateEnv(p.o.EnvPath, keys); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
}

// checkSubtitleKeys tries each new key against its service. An empty value removes a saved key
// and is not called. The key itself is never put in the error.
func checkSubtitleKeys(ctx context.Context, body settingsBody) error {
	var problems []string
	for _, k := range []struct {
		key   *string
		check func(context.Context, string) error
	}{
		{body.SubDL, subtitles.CheckSubDL},
		{body.OpenSubs, subtitles.CheckOpenSubtitles},
		{body.Gemini, subtitles.CheckGemini},
	} {
		if k.key == nil || strings.TrimSpace(*k.key) == "" {
			continue
		}
		if err := k.check(ctx, *k.key); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, ". "))
}

type botsBody struct {
	Add    string `json:"add"`
	Remove int64  `json:"remove"`
	// MakeAdmin lets adding a bot also make it an admin of the channel.
	MakeAdmin bool `json:"make_admin"`
}

func (p *panel) handleBots(w http.ResponseWriter, r *http.Request) {
	var body botsBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	cur, err := readFile(p.o.EnvPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	add := strings.TrimSpace(body.Add)
	switch {
	case add != "" && body.Remove != 0:
		writeError(w, http.StatusBadRequest, "add one bot or remove one bot, not both")
	case add != "":
		p.handleAddBot(w, r, cur, add, body.MakeAdmin)
	case body.Remove != 0:
		p.removeBot(w, cur.tokens, body.Remove)
	default:
		writeError(w, http.StatusBadRequest, "nothing to change")
	}
}

func (p *panel) removeBot(w http.ResponseWriter, tokens []string, remove int64) {
	next := make([]string, 0, len(tokens))
	for _, t := range tokens {
		id, _ := config.BotID(t)
		if id != remove {
			next = append(next, t)
		}
	}
	if len(next) == len(tokens) {
		writeError(w, http.StatusBadRequest, "that bot is not listed")
		return
	}
	if len(next) == 0 {
		writeError(w, http.StatusBadRequest, "keep at least one bot")
		return
	}
	// Dropping a bot must work even when another bot is not an admin. A Telegram
	// check of the remaining bots would refuse that save and leave the bad bot in place.
	if err := setup.UpdateEnv(p.o.EnvPath, map[string]string{"TELEGRAM_BOT_TOKENS": strings.Join(next, ",")}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
}

// commit checks the bots, then writes the file. A failed check leaves the file as it was.
func (p *panel) commit(r *http.Request, apiID int, hash string, channel int64, language string, tokens []string) (setup.Report, error) {
	var report setup.Report
	if p.o.Verify != nil {
		var err error
		report, err = p.o.Verify(r.Context(), apiID, hash, channel, tokens)
		if err != nil {
			return report, err
		}
		for _, b := range report.Bots {
			if !b.OK {
				return report, &rejected{report: report}
			}
		}
	}
	err := setup.UpdateEnv(p.o.EnvPath, map[string]string{
		"TELEGRAM_API_ID":     fmt.Sprint(apiID),
		"TELEGRAM_API_HASH":   hash,
		"TELEGRAM_CHANNEL_ID": fmt.Sprint(channel),
		"TELEGRAM_BOT_TOKENS": strings.Join(tokens, ","),
		"SUBTITLE_LANGUAGE":   language,
	})
	return report, err
}

type rejected struct{ report setup.Report }

func (e *rejected) Error() string {
	for _, b := range e.report.Bots {
		if !b.OK {
			if b.Error != "" {
				return b.Name + ": " + b.Error
			}
			return b.Name + " cannot read the channel"
		}
	}
	return "a bot cannot read the channel"
}

func writePanelError(w http.ResponseWriter, err error) {
	var bad *rejected
	if errors.As(err, &bad) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "bots": bad.report.Bots})
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

type fileSettings struct {
	apiID          int
	hash           string
	channel        int64
	language       string
	uiLanguage     string
	tokens         []string
	telegramSearch bool
	autoUpdate     bool
	indexQualities []string
	indexSkipCam   bool
	senders        []string
	subdlSet       bool
	openSubsSet    bool
	geminiSet      bool
}

func readFile(path string) (fileSettings, error) {
	m, err := godotenv.Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fileSettings{}, err
	}
	var s fileSettings
	if _, err := fmt.Sscan(m["TELEGRAM_API_ID"], &s.apiID); err != nil || s.apiID <= 0 {
		return fileSettings{}, errors.New("TELEGRAM_API_ID is missing from the settings file")
	}
	s.hash = m["TELEGRAM_API_HASH"]
	if s.hash == "" {
		return fileSettings{}, errors.New("TELEGRAM_API_HASH is missing from the settings file")
	}
	s.channel, err = config.ParseChannelID(m["TELEGRAM_CHANNEL_ID"])
	if err != nil {
		return fileSettings{}, fmt.Errorf("TELEGRAM_CHANNEL_ID: %w", err)
	}
	s.tokens, err = config.ParseTokens(m["TELEGRAM_BOT_TOKENS"])
	if err != nil {
		return fileSettings{}, fmt.Errorf("TELEGRAM_BOT_TOKENS: %w", err)
	}
	s.language = m["SUBTITLE_LANGUAGE"]
	s.subdlSet = strings.TrimSpace(m["SUBDL_API_KEYS"]) != ""
	s.openSubsSet = strings.TrimSpace(m["OPENSUBTITLES_API_KEY"]) != ""
	s.geminiSet = strings.TrimSpace(m["GEMINI_API_KEY"]) != ""
	if code, ok := config.NormalizeUILanguage(m["UI_LANGUAGE"]); ok {
		s.uiLanguage = code
	}
	s.telegramSearch = true
	if v, ok := m["TELEGRAM_SEARCH"]; ok && strings.EqualFold(strings.TrimSpace(v), "false") {
		s.telegramSearch = false
	}
	s.autoUpdate = strings.EqualFold(strings.TrimSpace(m["AUTO_UPDATE"]), "true") || strings.TrimSpace(m["AUTO_UPDATE"]) == "1"
	if q, err := indexqual.Parse(m[indexqual.Key]); err == nil {
		s.indexQualities = q.IDs()
	}
	s.indexSkipCam = indexqual.ParseSkipCAM(m[indexqual.SkipCAMKey])
	s.senders = append([]string{}, botinbox.ParseSenders(m[botinbox.AllowKey])...)
	return s, nil
}

func (p *panel) snapshot() (state, error) {
	cur, err := readFile(p.o.EnvPath)
	if err != nil {
		return state{}, err
	}
	live := map[int64]LiveBot{}
	if p.o.Bots != nil {
		for _, b := range p.o.Bots() {
			live[b.ID] = b
		}
	}
	s := state{ChannelID: cur.channel, Language: cur.language, UILanguage: cur.uiLanguage, SubDLSet: cur.subdlSet, OpenSubsSet: cur.openSubsSet, GeminiSet: cur.geminiSet, Bots: []botView{}, Seerr: p.o.Seerr, Accounts: []Account{}, TelegramSearch: cur.telegramSearch, AutoUpdate: cur.autoUpdate, IndexQualities: cur.indexQualities, IndexSkipCam: cur.indexSkipCam, Senders: cur.senders}
	// The API this build ships with is not a value the person chose. The panel says "default"
	// and never sends that id, even when only the hash was replaced.
	if defID, defHash, ok := config.DefaultAPI(); ok && cur.apiID == defID && cur.hash == defHash {
		s.DefaultAPI = true
	} else if defID, _, ok := config.DefaultAPI(); !ok || cur.apiID != defID {
		s.APIID = cur.apiID
	}
	if p.o.Accounts != nil {
		s.Accounts = p.o.Accounts()
	}
	for _, token := range cur.tokens {
		id, _ := config.BotID(token)
		view := botView{ID: id, Name: "bot " + strconv.FormatInt(id, 10), Hint: hint(token)}
		if b, ok := live[id]; ok {
			view.Connected = true
			view.OK = b.OK
			view.Admin = b.Admin
			view.Error = b.Error
			view.BotTalk = b.BotTalk
			view.Inline = b.Inline
			view.Counters = b.Counters
			if b.Name != "" {
				view.Name = "@" + strings.TrimPrefix(b.Name, "@")
			}
			if s.ChannelTitle == "" {
				s.ChannelTitle = b.ChannelTitle
			}
		}
		s.Bots = append(s.Bots, view)
	}
	if p.o.URLs != nil {
		for _, raw := range p.o.URLs() {
			s.Addresses = append(s.Addresses, address{URL: raw, Away: awayAddress(raw)})
		}
	}
	s.Local = p.o.Local != nil
	s.Sources = p.o.Sources != nil
	if p.o.Sessions != nil {
		s.Telegram = map[string]any{"sessions": p.o.Sessions()}
	}
	if p.o.Starting != nil && p.o.Starting() {
		s.Starting = true
	}
	if p.o.Paused != nil {
		s.Paused = p.o.Paused()
	}
	return s, nil
}

func hint(token string) string {
	if len(token) <= 4 {
		return token
	}
	return token[len(token)-4:]
}

// awayAddress reports addresses in 100.64.0.0/10, the range Tailscale uses.
func awayAddress(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}
