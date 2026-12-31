// Package jfapi is Kino's own media server. It speaks the part of the Jellyfin API that apps need
// to browse and to play files as they are, so Swiftfin, Findroid, Infuse and Streamyfin connect to
// Kino with no Jellyfin behind it.
package jfapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/syncplay"
)

// Streamer reads the files of the library. *gateway.FileServer does.
type Streamer interface {
	// ServeFile sends a file with byte ranges.
	ServeFile(w http.ResponseWriter, r *http.Request, f media.File)
	// Open reads parts of a file.
	Open(ctx context.Context, f media.File) io.ReaderAt
	// Warm fetches what a player needs to start a file.
	Warm(ctx context.Context, f media.File) error
}

// Options configures the server.
type Options struct {
	Store *Store
	// Files are the catalogs that make up the library.
	Files     []Files
	Streams   Streamer
	Subtitles *extsubs.Store
	// Metadata looks titles up. Nil shows them as the files name them.
	Metadata Metadata
	// ChannelID is the channel Thumbnail reads from.
	ChannelID int64
	// Thumbnail returns the picture Telegram made of a video. Nil turns those pictures off.
	Thumbnail func(ctx context.Context, messageID int) ([]byte, error)
	// ImageDir keeps downloaded pictures.
	ImageDir string
	// LibraryDir is where the indexer stores photos.
	LibraryDir string
	// Languages are the subtitle languages, the preferred one first.
	Languages []string
	// Events hears of everything that was watched to its end. It may be nil.
	Events *events.Bus
	Log    *slog.Logger
}

// Server answers the API.
type Server struct {
	opts    Options
	id      string
	store   *Store
	subs    *extsubs.Store
	lib     *library
	details *details
	index   facetCache
	logins  *limiter
	quick   *quickConnect
	warmed  *warmed
	images  singleflight.Group
	// imageBase is the TMDB image server. Tests point it elsewhere.
	imageBase string
	log       *slog.Logger
	handler   http.Handler
	// together holds the groups that watch at the same time, and sockets reaches their devices.
	together *syncplay.Manager
	sockets  *sockets
	// changeCheck is how often sockets look for library changes. Tests shorten it.
	changeCheck time.Duration
}

// New returns a Server. Its id and the key of its item ids are made on the first start and then kept.
func New(ctx context.Context, o Options) (*Server, error) {
	id, err := o.Store.secret(ctx, "server_id")
	if err != nil {
		return nil, fmt.Errorf("server id: %w", err)
	}
	key, err := o.Store.secret(ctx, "item_key")
	if err != nil {
		return nil, fmt.Errorf("item key: %w", err)
	}
	known, err := loadDetails(ctx, o.Store, o.Metadata, o.Log)
	if err != nil {
		return nil, fmt.Errorf("title details: %w", err)
	}
	s := &Server{
		opts: o, id: id, store: o.Store, subs: o.Subtitles, details: known, log: o.Log, imageBase: tmdbImages,
		lib:    &library{sources: o.Files, secret: []byte(key)},
		logins: &limiter{seen: map[string]failures{}, now: time.Now},
		quick:  newQuickConnect(),
		warmed: &warmed{last: map[string]int64{}},

		changeCheck: changeCheck,
	}
	s.startSyncPlay(syncPlayGrace)
	s.handler = s.routes()
	return s, nil
}

// routes lists every address in lower case. ServeHTTP folds the request the same way.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	open := func(h http.HandlerFunc, patterns ...string) { register(mux, h, patterns) }
	user := func(h http.HandlerFunc, patterns ...string) { register(mux, s.signedIn(h), patterns) }
	media := func(h http.HandlerFunc, patterns ...string) { register(mux, s.byItemID(h), patterns) }

	open(handleLanding, "GET /{$}", "GET /web", "GET /web/{rest...}")
	open(answer("Kino"), "GET /system/ping", "POST /system/ping")
	open(answer("Healthy"), "GET /health")
	open(s.handlePublicInfo, "GET /system/info/public")
	open(handleBranding, "GET /branding/configuration")
	open(noContent, "GET /branding/css", "GET /branding/css.css")
	open(handleTime, "GET /getutctime")
	open(answer(true), "GET /quickconnect/enabled")
	open(s.handleQuickStart, "POST /quickconnect/initiate", "GET /quickconnect/initiate")
	open(s.handleQuickState, "GET /quickconnect/connect")
	open(s.handleQuickLogin, "POST /users/authenticatewithquickconnect")
	open(s.handlePublicUsers, "GET /users/public")
	open(s.handleLogin, "POST /users/authenticatebyname")

	user(s.handleQuickApprove, "POST /quickconnect/authorize")
	user(s.handleInfo, "GET /system/info")
	user(s.handleEndpoint, "GET /system/endpoint")
	user(s.adminOnly(s.handleUsers), "GET /users")
	user(s.handleUser, "GET /users/me", "GET /users/{userid}")
	user(s.handleSessions, "GET /sessions")
	user(s.handleLogout, "POST /sessions/logout")
	user(handleDisplayPreferences, "GET /displaypreferences/{id}")
	user(handleBitrateTest, "GET /playback/bitratetest")
	user(s.handleSocket, "GET /socket")

	user(s.handleViews, "GET /users/{userid}/views", "GET /userviews")
	user(s.handleItems, "GET /users/{userid}/items", "GET /items")
	user(s.handleItem, "GET /users/{userid}/items/{itemid}", "GET /items/{itemid}")
	user(s.handleDeleteItem, "DELETE /items/{itemid}")
	user(s.handleResume, "GET /users/{userid}/items/resume", "GET /items/resume", "GET /useritems/resume")
	user(s.handleLatest, "GET /users/{userid}/items/latest", "GET /items/latest")
	user(s.handleSeasons, "GET /shows/{itemid}/seasons")
	user(s.handleEpisodes, "GET /shows/{itemid}/episodes")
	user(s.handleNextUp, "GET /shows/nextup")
	// A name can hold a slash, as "NB/GG Pictures" does.
	user(s.handleFacets(facetGenre), "GET /genres")
	user(s.handleFacet(facetGenre), "GET /genres/{name...}")
	user(s.handleFacets(facetPerson), "GET /persons")
	user(s.handleFacet(facetPerson), "GET /persons/{name...}")
	user(s.handleFacets(facetStudio), "GET /studios")
	user(s.handleFacet(facetStudio), "GET /studios/{name...}")

	user(s.handleCreatePlaylist, "POST /playlists")
	user(s.handlePlaylistItems, "GET /playlists/{playlistid}/items")
	user(s.handleAddToPlaylist, "POST /playlists/{playlistid}/items")
	user(s.handleRemoveFromPlaylist, "DELETE /playlists/{playlistid}/items")
	user(s.handleMoveInPlaylist, "POST /playlists/{playlistid}/items/{itemid}/move/{newindex}")

	user(s.adminOnly(s.handleCreateCollection), "POST /collections")
	user(s.adminOnly(s.handleEditCollection(addToCollection)), "POST /collections/{collectionid}/items")
	user(s.adminOnly(s.handleEditCollection(removeFromCollection)), "DELETE /collections/{collectionid}/items")

	user(s.handlePlaybackInfo, "GET /items/{itemid}/playbackinfo", "POST /items/{itemid}/playbackinfo")
	user(s.handleSegments, "GET /mediasegments/{itemid}")
	media(s.handleStream, "GET /videos/{itemid}/{stream}", "GET /items/{itemid}/download", "GET /items/{itemid}/file")
	media(s.handleSubtitle, "GET /videos/{itemid}/{sourceid}/subtitles/{index}/{name}",
		"GET /videos/{itemid}/{sourceid}/subtitles/{index}/{start}/{name}")
	media(s.handleImage, "GET /items/{itemid}/images/{imagetype}", "GET /items/{itemid}/images/{imagetype}/{imageindex}")

	user(s.handleReport(true), "POST /sessions/playing")
	user(s.handleReport(false), "POST /sessions/playing/progress", "POST /sessions/playing/stopped")
	user(s.handlePlayed(true), "POST /users/{userid}/playeditems/{itemid}", "POST /userplayeditems/{itemid}")
	user(s.handlePlayed(false), "DELETE /users/{userid}/playeditems/{itemid}", "DELETE /userplayeditems/{itemid}")
	user(s.handleFavorite(true), "POST /users/{userid}/favoriteitems/{itemid}", "POST /userfavoriteitems/{itemid}")
	user(s.handleFavorite(false), "DELETE /users/{userid}/favoriteitems/{itemid}", "DELETE /userfavoriteitems/{itemid}")
	user(s.handleUserData, "GET /useritems/{itemid}/userdata", "GET /users/{userid}/items/{itemid}/userdata")

	// Apps ask for these on their way to a page or a player. Kino has nothing to tell, and an error
	// would stop some of them.
	user(noContent, "POST /sessions/capabilities", "POST /sessions/capabilities/full", "POST /sessions/playing/ping",
		"POST /displaypreferences/{id}", "DELETE /videos/activeencodings")
	user(s.handleSimilar, "GET /items/{itemid}/similar", "GET /shows/{itemid}/similar", "GET /movies/{itemid}/similar")
	user(s.handleRecommendations, "GET /movies/recommendations")
	user(answer(resultOf[itemDTO](nil)), "GET /items/{itemid}/intros", "GET /users/{userid}/items/{itemid}/intros",
		"GET /items/suggestions", "GET /users/{userid}/suggestions", "GET /videos/{itemid}/additionalparts",
		"GET /shows/upcoming",
		"GET /channels", "GET /livetv/channels", "GET /livetv/programs", "GET /livetv/programs/recommended")
	user(answer([]struct{}{}), "GET /items/{itemid}/specialfeatures", "GET /users/{userid}/items/{itemid}/specialfeatures",
		"GET /items/{itemid}/localtrailers", "GET /users/{userid}/items/{itemid}/localtrailers")
	s.syncPlayRoutes(user)
	return mux
}

func register(mux *http.ServeMux, h http.HandlerFunc, patterns []string) {
	for _, p := range patterns {
		mux.HandleFunc(p, h)
	}
}

// ServeHTTP folds the address first: apps differ in the case of paths, some send a double slash
// after the server address, and some still use the /emby prefix.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Any site may read the API, as with Jellyfin. It proves nothing without a token.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range, X-Emby-Authorization, X-Emby-Token, X-MediaBrowser-Token")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	folded := r.Clone(r.Context())
	p := strings.TrimPrefix(path.Clean("/"+strings.ToLower(r.URL.Path)), "/emby/")
	folded.URL.Path, folded.URL.RawPath = "/"+strings.TrimPrefix(p, "/"), ""
	s.handler.ServeHTTP(w, folded)
}

// ID is the id apps know this server by.
func (s *Server) ID() string { return s.id }

// ForAdmins guards routes of other packages. They need the token of an administrator, as this API does.
func (s *Server) ForAdmins(next http.HandlerFunc) http.HandlerFunc {
	return s.signedIn(s.adminOnly(next))
}

func (s *Server) adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sessionOf(r).User.Admin {
			http.Error(w, "only an administrator may do this", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) (*snapshot, bool) {
	snap, err := s.lib.snapshot(r.Context())
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	return snap, true
}

// node finds the item in the address, which can also be in ownViews, or answers 404.
func (s *Server) node(w http.ResponseWriter, r *http.Request) (*node, bool) {
	snap, ok := s.snapshot(w, r)
	if !ok {
		return nil, false
	}
	id := normalID(r.PathValue("itemid"))
	n := snap.byID[id]
	if n == nil {
		own, err := s.ownViews(r, snap)
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		n = ownItem(own, id)
	}
	if n == nil {
		http.NotFound(w, r)
		return nil, false
	}
	return n, true
}

// fail answers an error of this server. The details go to the log only.
func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("media server request failed", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func writeJSON(w http.ResponseWriter, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

// RefreshMetadata looks up titles that are new or whose details are old.
func (s *Server) RefreshMetadata(ctx context.Context) error {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return err
	}
	return s.details.refresh(ctx, snap)
}

// TitleIDs returns the TMDB and IMDb ids of a file's film, or of its series. Unknown ids are empty.
func (s *Server) TitleIDs(ctx context.Context, f media.File) (tmdb int, imdb string) {
	n := s.titleOf(ctx, f)
	if n == nil {
		return 0, ""
	}
	if err := s.details.ensure(ctx, n); err != nil {
		s.log.Debug("cannot read title details", "err", err)
	}
	found := s.facts(n)
	return found.tmdb, found.imdb
}

// KnownIDs is TitleIDs without a question to TMDB, for a caller that goes through many files again and
// again. RefreshMetadata brings the ids that are not known yet.
func (s *Server) KnownIDs(ctx context.Context, f media.File) (tmdb int, imdb string) {
	n := s.titleOf(ctx, f)
	if n == nil {
		return 0, ""
	}
	found := s.facts(n)
	return found.tmdb, found.imdb
}

// titleOf returns the film of a file, or the series of an episode. Nil means it is not in the library.
func (s *Server) titleOf(ctx context.Context, f media.File) *node {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return nil
	}
	n := snap.files[fileKey{f.ChannelID, f.MessageID}]
	if n == nil {
		return nil
	}
	if series := n.series(); series != nil {
		return series
	}
	return n
}

// Favorites returns the TMDB ids of the films and series any user marked. An episode or a season
// counts as its series.
func (s *Server) Favorites(ctx context.Context) (movies, series map[int]bool, err error) {
	snap, err := s.lib.snapshot(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids, err := s.store.favoriteItems(ctx)
	if err != nil {
		return nil, nil, err
	}
	waiting, err := s.store.allWaitingFavorites(ctx)
	if err != nil {
		return nil, nil, err
	}
	movies, series = map[int]bool{}, map[int]bool{}
	for key := range waiting {
		if key.series {
			series[key.tmdb] = true
		} else {
			movies[key.tmdb] = true
		}
	}
	for _, id := range ids {
		n := snap.byID[id]
		if n == nil {
			continue
		}
		into := movies
		if show := n.series(); show != nil {
			n, into = show, series
		}
		if tmdb := s.details.tmdbID(n); tmdb > 0 {
			into[tmdb] = true
		}
	}
	return movies, series, nil
}
