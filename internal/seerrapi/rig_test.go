package seerrapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	adminName  = "admin"
	memberName = "guest"
	password   = "correct horse"
)

// Titles of the TMDB stub.
const (
	matrix    = 603 // in the library
	inception = 27205
	someShow  = 500 // season 1 is complete in the library, season 2 lacks an episode, season 3 is missing
	newShow   = 700
)

const (
	matrixJSON    = `{"id":603,"media_type":"movie","title":"The Matrix","original_title":"The Matrix","release_date":"1999-03-31","poster_path":"/matrix.jpg","vote_average":8.2,"genre_ids":[28]}`
	inceptionJSON = `{"id":27205,"media_type":"movie","title":"Inception","original_title":"Inception","release_date":"2010-07-15","poster_path":"/inception.jpg"}`
	someShowJSON  = `{"id":500,"media_type":"tv","name":"Some Show","original_name":"Some Show","first_air_date":"2020-01-01","poster_path":"/show.jpg",
		"seasons":[{"id":1,"season_number":0,"episode_count":4},{"id":2,"season_number":1,"episode_count":2},{"id":3,"season_number":2,"episode_count":2},{"id":4,"season_number":3,"episode_count":8}]}`
	newShowJSON = `{"id":700,"media_type":"tv","name":"New Show","first_air_date":"2024-01-01","poster_path":null,
		"seasons":[{"id":5,"season_number":0,"episode_count":1},{"id":6,"season_number":1,"episode_count":6},{"id":7,"season_number":2,"episode_count":0}]}`
	personJSON = `{"id":9,"media_type":"person","name":"Somebody"}`
)

func listJSON(entries ...string) string {
	return `{"page":1,"total_pages":900,"total_results":2,"results":[` + strings.Join(entries, ",") + `]}`
}

// stubTMDB answers like TMDB. Down makes every call fail.
type stubTMDB struct {
	mu    sync.Mutex
	down  bool
	asked []string
	// pages answer in place of those below, by path.
	pages map[string]string
}

func (s *stubTMDB) setDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func (s *stubTMDB) last() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked[len(s.asked)-1]
}

func (s *stubTMDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	down := s.down
	s.asked = append(s.asked, r.URL.String())
	extra, extraOK := s.pages[r.URL.Path]
	s.mu.Unlock()
	routes := map[string]string{
		"/discover/movie":     listJSON(matrixJSON, inceptionJSON),
		"/discover/tv":        listJSON(someShowJSON, newShowJSON),
		"/trending/all/day":   listJSON(matrixJSON, personJSON, someShowJSON),
		"/trending/movie/day": listJSON(inceptionJSON),
		"/trending/tv/day":    listJSON(newShowJSON),
		"/search/multi":       listJSON(inceptionJSON, personJSON, newShowJSON),
		"/movie/603":          matrixJSON, "/movie/27205": inceptionJSON, "/tv/500": someShowJSON, "/tv/700": newShowJSON,
		"/tv/500/season/1": `{"name":"Season One","episodes":[{"episode_number":1,"name":"Pilot","still_path":"/still.jpg"}]}`,
	}
	body, ok := routes[r.URL.Path]
	if extraOK {
		body, ok = extra, true
	}
	switch {
	case down:
		http.Error(w, "down", http.StatusInternalServerError)
	case !ok:
		http.NotFound(w, r)
	default:
		_, _ = io.WriteString(w, body)
	}
}

// rig is the queue over a real media server, catalog and database. Only TMDB is a stub.
type rig struct {
	*testing.T
	cat      *catalog.Catalog
	accounts *jfapi.Store
	service  *Service
	tmdb     *stubTMDB
	web      *httptest.Server
	panel    *Panel
	api      *jfapi.Server
	files    int
}

func newRig(t *testing.T, withTMDB bool) *rig {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cat, err := catalog.Open(filepath.Join(dir, "catalog.db"))
	must(err)
	t.Cleanup(func() { cat.Close() })
	accounts, err := jfapi.OpenStore(filepath.Join(dir, "kino.db"))
	must(err)
	t.Cleanup(func() { accounts.Close() })
	_, err = accounts.CreateUser(ctx, adminName, password, true)
	must(err)
	_, err = accounts.CreateUser(ctx, memberName, password, false)
	must(err)

	r := &rig{T: t, cat: cat, accounts: accounts, tmdb: &stubTMDB{}}
	r.add("Movies/The Matrix (1999) [tmdbid-603]/The Matrix (1999).strm")
	r.add("Shows/Some Show (2020) [tmdbid-500]/Season 01/Some Show S01E01.strm")
	r.add("Shows/Some Show (2020) [tmdbid-500]/Season 01/Some Show S01E02.strm")
	r.add("Shows/Some Show (2020) [tmdbid-500]/Season 02/Some Show S02E01.strm")

	stub := httptest.NewServer(r.tmdb)
	t.Cleanup(stub.Close)
	server := jfapi.Options{Store: accounts, Files: []jfapi.Files{cat}, Log: log}
	options := Options{Accounts: accounts, Log: log}
	if withTMDB {
		client := &tmdb.Client{Key: "key", Base: stub.URL}
		server.Metadata, options.Titles = client, client
	}
	api, err := jfapi.New(ctx, server)
	must(err)
	must(api.RefreshMetadata(ctx))
	r.api = api
	options.Users, options.Library = api, freshLibrary{accounts, server, log}
	r.service, err = New(ctx, options)
	must(err)
	r.panel = &Panel{
		Service: r.service, Login: func() jfapi.Login { return jfapi.Login{User: adminName, Password: password} },
		URLs:  func() []string { return []string{"http://localhost:8099", "http://192.168.1.4:8099"} },
		Cache: func() (int64, int64) { return 300, 1000 },
	}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", r.service.Handler())
	r.panel.Mount(mux, "/panel", func(h http.HandlerFunc) http.HandlerFunc { return h })
	r.web = httptest.NewServer(mux)
	t.Cleanup(r.web.Close)
	return r
}

// freshLibrary reads the catalog on every call. The media server keeps what it read for a while.
type freshLibrary struct {
	accounts *jfapi.Store
	options  jfapi.Options
	log      *slog.Logger
}

func (f freshLibrary) Titles(ctx context.Context) ([]jfapi.Title, error) {
	api, err := jfapi.New(ctx, f.options)
	if err != nil {
		return nil, err
	}
	return api.Titles(ctx)
}

// add puts a file into the library.
func (r *rig) add(path string) {
	r.Helper()
	r.files++
	err := r.cat.Put(r.Context(), media.File{
		MessageID: r.files, ChannelID: 7, DocID: int64(r.files), Size: 10, FileName: "file.mkv", RelPath: path, Date: time.Unix(1_700_000_000, 0),
	})
	if err != nil {
		r.Fatal(err)
	}
}

type reply struct {
	*http.Response
	body string
}

// session is one app that talks to the queue.
type session struct {
	*rig
	headers map[string]string
}

func (r *rig) anonymous() session { return session{r, nil} }

func (r *rig) signIn(name string) session {
	r.Helper()
	res := r.anonymous().send(http.MethodPost, "/api/v1/auth/jellyfin", `{"username":"`+name+`","password":"`+password+`"}`)
	if res.StatusCode != http.StatusOK {
		r.Fatalf("sign in answered %d: %s", res.StatusCode, res.body)
	}
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			return session{r, map[string]string{"Cookie": sessionCookie + "=" + c.Value}}
		}
	}
	r.Fatal("sign in set no cookie")
	return session{}
}

func (s session) send(method, path, body string) reply {
	s.Helper()
	req, err := http.NewRequest(method, s.web.URL+path, strings.NewReader(body))
	if err != nil {
		s.Fatal(err)
	}
	for k, v := range s.headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		s.Fatal(err)
	}
	return reply{res, string(raw)}
}

// do expects a status and reads the JSON answer into v, unless v is nil.
func (s session) do(status int, method, path, body string, v any) {
	s.Helper()
	res := s.send(method, path, body)
	if res.StatusCode != status {
		s.Fatalf("%s %s answered %d, want %d: %s", method, path, res.StatusCode, status, res.body)
	}
	if v == nil {
		return
	}
	if err := json.Unmarshal([]byte(res.body), v); err != nil {
		s.Fatalf("%v in %s", err, res.body)
	}
}

func (s session) get(path string, v any) {
	s.Helper()
	s.do(http.StatusOK, http.MethodGet, path, "", v)
}
