// Package kinotest runs the parts of Kino that apps talk to, over a small library and a stub of TMDB,
// for the tests of programs that call them.
package kinotest

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/access"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/front"
	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

// The library holds The Matrix and two episodes of Some Show. TMDB also knows Inception and Dune.
const (
	Inception = 27205
	Dune      = 438631
	SomeShow  = 500

	inception = `{"id":27205,"media_type":"movie","title":"Inception","release_date":"2010-07-15"}`
	someShow  = `{"id":500,"media_type":"tv","name":"Some Show","first_air_date":"2020-01-01",
		"seasons":[{"season_number":1,"episode_count":2},{"season_number":2,"episode_count":8}]}`
)

// Service is a running Kino.
type Service struct {
	URL string
	// Env is its settings file, with the panel code next to it.
	Env string
	API *jfapi.Server
	// Admin and Member are two accounts.
	Admin, Member jfapi.User
	store         *jfapi.Store
}

type mounters []setup.Mounter

func (m mounters) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	for _, one := range m {
		one.Mount(mux, prefix, guard)
	}
}

// Start runs a service until the test ends.
func Start(t *testing.T) *Service {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Service{Env: filepath.Join(dir, ".env")}

	cat, err := catalog.Open(filepath.Join(dir, "catalog.db"))
	must(err)
	t.Cleanup(func() { cat.Close() })
	for i, path := range []string{
		"Movies/The Matrix (1999) [tmdbid-603]/The Matrix (1999).strm",
		"Shows/Some Show (2020) [tmdbid-500]/Season 01/Some Show S01E01.strm",
		"Shows/Some Show (2020) [tmdbid-500]/Season 01/Some Show S01E02.strm",
	} {
		must(cat.Put(ctx, media.File{
			MessageID: i + 1, ChannelID: 7, DocID: int64(i + 1), Size: 10, FileName: "file.1080p.mkv", RelPath: path, Date: time.Unix(1_700_000_000, 0),
		}))
	}
	s.store, err = jfapi.OpenStore(filepath.Join(dir, "kino.db"))
	must(err)
	t.Cleanup(func() { s.store.Close() })
	s.Admin, err = s.store.CreateUser(ctx, "admin", "correct horse", true)
	must(err)
	s.Member, err = s.store.CreateUser(ctx, "guest", "correct horse", false)
	must(err)

	stub := httptest.NewServer(http.HandlerFunc(answerTMDB))
	t.Cleanup(stub.Close)
	titles := &tmdb.Client{Key: "key", Base: stub.URL}
	subs := &extsubs.Store{Dir: filepath.Join(dir, "subtitles"), Catalog: cat, ChannelID: 7, Languages: []string{"en"}, Log: log}
	s.API, err = jfapi.New(ctx, jfapi.Options{Store: s.store, Files: []jfapi.Files{cat}, Metadata: titles, Subtitles: subs, Log: log})
	must(err)
	queue, err := seerrapi.New(ctx, seerrapi.Options{Accounts: s.store, Users: s.API, Library: s.API, Titles: titles, Log: log})
	must(err)
	book, err := rules.Open(ctx, s.store.DB())
	must(err)
	rulesPanel := &rules.Panel{Book: book, Ready: map[rules.Action]bool{rules.FindSubtitle: true}}
	login := jfapi.NewFirstLogin(filepath.Join(dir, "login.json"), jfapi.Login{User: s.Admin.Name})

	code, err := access.Code(s.Env)
	must(err)
	admin := http.NewServeMux()
	rulesPanel.Mount(admin, "/kino", s.API.ForAdmins)
	admin.HandleFunc("GET /kino/status", s.API.ForAdmins(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"version":"test","bots":[]}`)
	}))
	web := httptest.NewServer(front.Handler(front.Options{
		Gateway: http.NotFoundHandler(), API: s.API, Requests: queue.Handler(), Admin: admin,
		Panel: panel.New(panel.Options{Code: code, Requests: mounters{
			&seerrapi.Panel{Service: queue, Login: login.Get}, &jfapi.Panel{Server: s.API, Login: login}, rulesPanel,
		}}),
	}))
	t.Cleanup(web.Close)
	s.URL = web.URL
	listen := strings.TrimPrefix(web.URL, "http://")
	must(os.WriteFile(s.Env, []byte("GATEWAY_LISTEN="+listen+"\n"), 0o600))
	// Reading the settings file sets the environment. This puts it back after the test.
	t.Setenv("GATEWAY_LISTEN", listen)
	return s
}

// Token signs a user in.
func (s *Service) Token(t *testing.T, u jfapi.User) string {
	t.Helper()
	token, err := s.store.IssueToken(t.Context(), u.ID, jfapi.Device{Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// Revoke ends a sign-in.
func (s *Service) Revoke(t *testing.T, token string) {
	t.Helper()
	if err := s.store.RevokeToken(t.Context(), token); err != nil {
		t.Fatal(err)
	}
}

// SignsIn tells whether the password of an account is right.
func (s *Service) SignsIn(t *testing.T, name, password string) bool {
	t.Helper()
	_, err := s.store.CheckPassword(t.Context(), name, password)
	return err == nil
}

func answerTMDB(w http.ResponseWriter, r *http.Request) {
	body, ok := map[string]string{
		"/search/multi": `{"page":1,"total_pages":1,"total_results":2,"results":[` + inception + `,` + someShow + `]}`,
		"/movie/27205":  inception,
		"/movie/438631": `{"id":438631,"title":"Dune","release_date":"2021-09-15"}`,
		"/movie/603":    `{"id":603,"title":"The Matrix","release_date":"1999-03-31","overview":"A hacker wakes up."}`,
		"/tv/500":       someShow,
	}[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	_, _ = io.WriteString(w, body)
}
