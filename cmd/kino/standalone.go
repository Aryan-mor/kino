package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/Aryan-mor/kino/internal/blockstore"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/discovery"
	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/explore"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/gateway"
	"github.com/Aryan-mor/kino/internal/indexer"
	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/localplay"
	"github.com/Aryan-mor/kino/internal/managed"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/prepare"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tguser"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// metadataEvery is how often new titles are looked up.
const metadataEvery = time.Minute

// preparer gets new files ready for playback. *jellyfin.Prober does it through an external
// Jellyfin, and ownFiles for the built-in media server.
type preparer interface {
	Run(ctx context.Context, refresh bool) error
	RefreshMetadata(ctx context.Context, changed []media.File) error
}

// ownFiles prepares files for the built-in media server.
type ownFiles struct {
	worker *prepare.Worker
	api    *jfapi.Server
}

func (o ownFiles) Run(ctx context.Context, _ bool) error { return o.worker.Run(ctx) }

// retrier copies the worker for Retry, which goes through the same files every minute.
func (o ownFiles) retrier() *prepare.Worker {
	worker := *o.worker
	worker.Titles = func(ctx context.Context, f media.File) prepare.IDs {
		id, imdb := o.api.KnownIDs(ctx, f)
		return prepare.IDs{TMDB: id, IMDb: imdb}
	}
	return &worker
}

// retrySubtitles looks again for the subtitles of wanted titles, until ctx ends. It is not a part of Run,
// which is called only when something was posted and holds up the next sync.
func retrySubtitles(ctx context.Context, worker *prepare.Worker, log *slog.Logger) {
	repeatWork(ctx, metadataEvery, func(work context.Context) {
		if err := worker.Retry(work); err != nil && work.Err() == nil {
			log.Warn("cannot look for missing subtitles", "err", err)
		}
	})
}

func (o ownFiles) RefreshMetadata(ctx context.Context, _ []media.File) error {
	return o.api.RefreshMetadata(ctx)
}

// builtin is Kino's own media server and what belongs to it.
type builtin struct {
	api   *jfapi.Server
	store *jfapi.Store
	subs  *extsubs.Store
	login *jfapi.FirstLogin
	// queue holds what people ask for, and asked hands it to the Telegram search.
	queue *seerrapi.Service
	asked *requestQueue
	// picks lets a person pick another file of a film.
	picks *picker
	// titles is nil without a TMDB key.
	titles *tmdb.Client
	// indexer is set once the service has started, which is after the panel is served.
	indexer atomic.Pointer[indexer.Indexer]
	events  *events.Bus
	rules   *rules.Book
	// played holds the videos of folders on this computer.
	played *localplay.Service
}

func builtinCredentialsFile(cfg config.Config) string {
	return filepath.Join(cfg.DataDir, "kino-credentials.json")
}

func databaseFile(cfg config.Config) string { return filepath.Join(cfg.DataDir, "kino.db") }

// openBuiltin starts the built-in media server over the main catalog, the local files and, when there
// is one, the personal catalog. The caller closes its store.
func openBuiltin(ctx context.Context, cfg config.Config, cat, homeCat *catalog.Catalog, played *localplay.Service, pool *tgpool.Pool, streams *gateway.FileServer, log *slog.Logger) (*builtin, error) {
	store, err := jfapi.OpenStore(databaseFile(cfg))
	if err != nil {
		return nil, fmt.Errorf("open the user database: %w", err)
	}
	b := &builtin{store: store, events: events.New(log), played: played}
	played.Events = b.events
	if err := b.start(ctx, cfg, cat, homeCat, pool, streams, log); err != nil {
		store.Close()
		return nil, err
	}
	return b, nil
}

func (b *builtin) start(ctx context.Context, cfg config.Config, cat, homeCat *catalog.Catalog, pool *tgpool.Pool, streams *gateway.FileServer, log *slog.Logger) error {
	login, err := jfapi.EnsureAdmin(ctx, b.store, builtinCredentialsFile(cfg), cfg.AdminUser, cfg.AdminPassword)
	if errors.Is(err, jfapi.ErrLoginFile) {
		// A slip while editing the file must not keep the server from starting.
		log.Warn("the first login is not shown", "err", err)
	} else if err != nil {
		return err
	}
	if b.rules, err = rules.Open(ctx, b.store.DB()); err != nil {
		return err
	}
	b.events.Subscribe(ctx, func(e events.Event) {
		log.Debug("event", "name", e.Name, "message", e.File.MessageID, "tmdb", e.TMDB, "title", e.Title)
	})
	b.login = jfapi.NewFirstLogin(builtinCredentialsFile(cfg), login)
	b.subs = &extsubs.Store{
		Dir: filepath.Join(cfg.DataDir, "subtitles"), Catalog: cat, Channel: pool, ChannelID: cfg.ChannelID,
		Beside: b.played.Subtitles, Languages: cfg.SubtitleLanguages, Log: log,
	}
	options := jfapi.Options{
		Store: b.store, Files: []jfapi.Files{cat, b.played.Cat}, Streams: streams, Subtitles: b.subs, ChannelID: cfg.ChannelID,
		Thumbnail: pool.Thumbnail, ImageDir: filepath.Join(cfg.DataDir, "images"), LibraryDir: cfg.LibraryDir,
		Languages: cfg.SubtitleLanguages, Events: b.events, Log: log,
	}
	if homeCat != nil {
		options.Files = append(options.Files, homeCat)
	}
	requests := seerrapi.Options{Accounts: b.store, Events: b.events, Log: log}
	titles := titleLookup(cfg)
	b.titles = titles
	if titles != nil {
		options.Metadata, requests.Titles = titles, titles
	} else {
		log.Info("TMDB_API_KEY is not set, so titles have no posters or descriptions")
	}
	if b.api, err = jfapi.New(ctx, options); err != nil {
		return err
	}
	requests.Users, requests.Library = b.api, b.api
	if b.queue, err = seerrapi.New(ctx, requests); err != nil {
		return err
	}
	b.asked = newRequestQueue(b.queue, titles, log)
	b.picks = &picker{titles: titles, cat: cat, folder: b.api.MovieFolder, log: log}
	b.queue.OnRequest(b.asked.search)
	return nil
}

// credentials is the first login while its password still works.
func (b *builtin) credentials() managed.Credentials {
	login := b.login.Get()
	return managed.Credentials{User: login.User, Password: login.Password}
}

// mounters adds the endpoints of several parts to one page.
type mounters []setup.Mounter

func (m mounters) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	for _, one := range m {
		one.Mount(mux, prefix, guard)
	}
}

// panel serves the request queue, the accounts and the connection details to the desktop app.
func (b *builtin) panel(cfg config.Config, cache *blockstore.Store, token string, log *slog.Logger) setup.Mounter {
	return mounters{
		&seerrapi.Panel{
			Service: b.queue, URLs: func() []string { return reachableAddresses(cfg.GatewayListen) },
			Login: b.login.Get,
			Cache: func() (int64, int64) { return cacheUse(cache) },
		},
		&jfapi.Panel{Server: b.api, Login: b.login},
		b.picks,
		&indexer.Panel{Indexer: b.indexer.Load},
		b.rulesPanel(cfg),
		&localplay.Panel{Service: b.played},
		&explore.Panel{
			Library: b.api, ChannelID: cfg.ChannelID, Delete: b.deleteFile, Owner: b.owner, Token: token, Log: log,
		},
	}
}

// owner is the account whose favorites the desktop app shows.
func (b *builtin) owner(ctx context.Context) (string, error) {
	users, err := b.store.Users(ctx)
	if err != nil {
		return "", err
	}
	owner := jfapi.Owner(users, b.login.Get().User)
	if owner.ID == "" {
		return "", errors.New("there is no administrator")
	}
	return owner.ID, nil
}

// deleteFile removes a post from the library channel. The indexer comes up after the panel does.
func (b *builtin) deleteFile(ctx context.Context, messageID int) error {
	idx := b.indexer.Load()
	if idx == nil {
		return explore.ErrStarting
	}
	return idx.Delete(ctx, messageID)
}

func (b *builtin) rulesPanel(cfg config.Config) *rules.Panel {
	return &rules.Panel{Book: b.rules, Ready: map[rules.Action]bool{
		rules.FindSubtitle:      cfg.SubtitleLanguage != "",
		rules.TranslateSubtitle: translated(cfg.SubtitleLanguages) != "" && cfg.SubtitlesOnline && cfg.GeminiAPIKey != "",
		rules.ExtractSubtitles:  archivesSubtitles(cfg),
	}}
}

func cacheUse(cache *blockstore.Store) (used, limit int64) {
	limit, _ = cache.Limits()
	return cache.Total(), limit
}

// admin serves the status and the rules to an administrator who signed in like an app does. The
// panel has the same behind its own code, which no app gets.
func (b *builtin) admin(cfg config.Config, cache *blockstore.Store, bots func() []panel.LiveBot) http.Handler {
	mux := http.NewServeMux()
	status := &statusPage{totals: b.queue.Totals, bots: bots, cache: func() (int64, int64) { return cacheUse(cache) }}
	mounters{status, b.rulesPanel(cfg)}.Mount(mux, "/kino", b.api.ForAdmins)
	return mux
}

// titleLookup is where the built-in media server finds titles. It uses TMDB_API_KEY when set,
// falling back to the built-in default TMDB key, and is nil with an external Jellyfin.
func titleLookup(cfg config.Config) *tmdb.Client {
	if !cfg.Standalone() {
		return nil
	}
	key := tmdb.EffectiveKey(cfg.TMDBAPIKey)
	if key == "" {
		return nil
	}
	return tmdb.New(key)
}

// applyCountryRule keeps new files from excluded countries out of the library, unless somebody asked
// for the title or marked it as a favorite. What is in the library stays until a person removes it in
// the app: until this rule existed here, an excluded country only changed what was added from trending,
// and nobody expects an update to remove films.
func (b *builtin) applyCountryRule(idx *indexer.Indexer, envPath string) {
	defer b.indexer.Store(idx) // last, because the panel may use it at once
	if b.titles == nil {
		return
	}
	idx.KeepListed = true
	idx.SetCountryFilter((&tmdb.Places{Client: b.titles}).Origin, envPath)
	idx.SetRequested(b.wants)
}

// wants reports that somebody requested this title or marked it as a favorite.
func (b *builtin) wants(ctx context.Context, tmdb int, series bool) (bool, error) {
	if asked, err := b.queue.Wants(ctx, tmdb, series); err != nil || asked {
		return asked, err
	}
	movies, shows, err := b.api.Favorites(ctx)
	if series {
		return shows[tmdb], err
	}
	return movies[tmdb], err
}

// answerSearches lets apps on the home network find this server by themselves.
func (b *builtin) answerSearches(ctx context.Context, listen string, log *slog.Logger) {
	server := &discovery.Server{ID: b.api.ID(), Name: jfapi.ServerName, Listen: listen, Log: log}
	if !server.Reachable() {
		return
	}
	if err := server.Run(ctx); err != nil {
		log.Warn("apps cannot find this server by themselves, type its address instead", "port", discovery.Port, "err", err)
	}
}

// refreshMetadata keeps the title details of new files coming until ctx ends.
func (b *builtin) refreshMetadata(ctx context.Context, log *slog.Logger) {
	repeatWork(ctx, metadataEvery, func(work context.Context) {
		if err := b.api.RefreshMetadata(work); err != nil && work.Err() == nil {
			log.Warn("cannot read title details", "err", err)
		}
		if err := b.queue.Refresh(work); err != nil && work.Err() == nil {
			log.Warn("cannot refresh the requests", "err", err)
		}
	})
}

// preparer measures new files and finds their subtitles. ffprobe is used when it is installed.
func (b *builtin) preparer(ctx context.Context, cfg config.Config, envPath string, cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, engine *gateway.Engine, lib *library.Library, log *slog.Logger) (ownFiles, error) {
	worker := &prepare.Worker{
		Catalog: cat, Store: b.subs, Window: engine, StreamURL: lib.StreamURL, Settings: envPath,
		Rules: b.rules, Events: b.events, Log: log,
		Titles: func(ctx context.Context, f media.File) prepare.IDs {
			id, imdb := b.api.TitleIDs(ctx, f)
			return prepare.IDs{TMDB: id, IMDb: imdb}
		},
	}
	if cfg.ExtractBytesPerSecond > 0 {
		worker.Open = func(ctx context.Context, f media.File) io.ReaderAt {
			return pool.Open(ctx, f.MessageID, f.DocID, f.Size)
		}
	}
	saved := &savedTitles{favorites: b.api.Favorites, requested: b.queue.Wants, root: savedRoot(cfg.DataDir), log: log}
	tools, err := subtitles.FindTools(cfg.FFprobePath)
	if err != nil {
		log.Info("ffprobe was not found, so the tracks inside a video are guessed from its name", "err", err)
	} else {
		worker.Tools = &tools
	}
	if cfg.SubtitleLanguage == "" {
		log.Info("SUBTITLE_LANGUAGE is not set, so no subtitles are searched")
	} else if worker.Resolvers, err = newResolvers(ctx, cfg, cfg.SubtitleLanguages, cat, pool, users, tools, saved, log); err != nil {
		return ownFiles{}, err
	}
	return ownFiles{worker: worker, api: b.api}, nil
}
