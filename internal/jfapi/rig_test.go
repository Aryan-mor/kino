package jfapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/blockstore"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/gateway"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	testChannel  = 77
	testUser     = "admin"
	testPassword = "correct horse"
	clientHeader = `MediaBrowser Client="Findroid", Device="Pixel%208", DeviceId="dev-1", Version="0.15"`

	srtText = "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:01:00,000 --> 00:01:02,000\nLater\n"
)

// Message ids of the test library.
const (
	matrixHD = iota + 1
	matrix4K
	arrival
	showS1E1
	showS1E2
	showS2E1
	showSpecial
	homeClip
	homePhoto
)

func TestMain(m *testing.M) {
	hashRounds = 10 // the real number of rounds would make every test slow
	os.Exit(m.Run())
}

// fileBytes is what Telegram holds for a file. Every byte depends on its place, so a wrong range shows.
func fileBytes(size int64) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

type telegram struct{ subtitle []byte }

func (telegram) FetchBlock(_ context.Context, _ int, _, block, size int64) ([]byte, error) {
	start := block * media.BlockSize
	return fileBytes(size)[start:min(start+media.BlockSize, size)], nil
}

func (t telegram) Download(context.Context, int, int64, int64) ([]byte, error) {
	return t.subtitle, nil
}

type fakeTMDB struct{ calls int }

func (f *fakeTMDB) Find(_ context.Context, title string, _ int, series bool) (int, bool, error) {
	f.calls++
	return 500, series && title == "Some Show", nil
}

func (f *fakeTMDB) Title(_ context.Context, id int, _ bool) (tmdb.Title, error) {
	f.calls++
	switch id {
	case 603:
		return tmdb.Title{
			ID: 603, IMDb: "tt0133093", Name: "The Matrix", Overview: "Neo wakes up.", Date: "1999-03-31", Rating: 8.22,
			Genres: []string{"Action", "Science Fiction"}, Minutes: 136, Poster: "/poster.jpg", Backdrop: "/back.jpg",
			Studios: []string{"Tiger, Inc."}, People: []tmdb.Credit{
				{ID: 6384, Name: "Keanu Reeves", Job: tmdb.JobActor, Role: "Neo", Profile: "/keanu.jpg"},
				{ID: 9340, Name: "Lana Wachowski", Job: tmdb.JobDirector, Role: "Director"},
			},
		}, nil
	case 500:
		return tmdb.Title{
			ID: 500, Name: "Some Show", Status: "Returning Series", Date: "2020-01-01", Genres: []string{"Drama"}, Poster: "/show.jpg",
			Studios: []string{"NB/GG Pictures"}, People: []tmdb.Credit{{ID: 6384, Name: "Keanu Reeves", Job: tmdb.JobActor, Role: "Himself"}},
		}, nil
	}
	return tmdb.Title{}, tmdb.ErrNotFound
}

func (f *fakeTMDB) Season(_ context.Context, _, number int) (tmdb.Season, error) {
	f.calls++
	if number != 1 {
		return tmdb.Season{}, tmdb.ErrNotFound
	}
	return tmdb.Season{Number: 1, Name: "Season One", Episodes: []tmdb.Episode{
		{Number: 1, Name: "Pilot", Overview: "It starts.", Date: "2020-01-01", Still: "/still.jpg"},
		{Number: 2, Name: "Second"},
	}}, nil
}

// rig is a server over a real catalog, block cache and gateway. Only Telegram and TMDB are fakes.
type rig struct {
	*testing.T
	server *Server
	http   *httptest.Server
	store  *Store
	tmdb   *fakeTMDB
	dir    string
	user   User
	token  string
}

func testFiles() []media.File {
	file := func(id int, name, rel string, height, seconds int) media.File {
		return media.File{
			MessageID: id, ChannelID: testChannel, DocID: int64(1000 + id), Size: 2*media.BlockSize + 500, Height: height,
			Width: height * 16 / 9, MIME: "video/x-matroska", FileName: name, RelPath: rel, DurationSeconds: seconds,
			Date: time.Unix(int64(1_700_000_000+id*86400), 0),
		}
	}
	const matrix, show = "Movies/The Matrix (1999) [tmdbid-603]/", "Shows/Some Show (2020)/"
	files := []media.File{
		file(matrixHD, "The.Matrix.1999.1080p.x265.DDP5.1.mkv", matrix+"The Matrix (1999) - 1080p.strm", 1080, 1000),
		file(matrix4K, "The.Matrix.1999.2160p.mkv", matrix+"The Matrix (1999) - 2160p.strm", 2160, 1000),
		file(arrival, "Arrival.2016.720p.mp4", "Movies/Arrival (2016)/Arrival (2016).strm", 720, 1000),
		file(showS1E1, "Some.Show.S01E01.mkv", show+"Season 01/Some Show S01E01.strm", 1080, 1000),
		file(showS1E2, "Some.Show.S01E02.mkv", show+"Season 01/Some Show S01E02.strm", 1080, 1000),
		file(showS2E1, "Some.Show.S02E01.mkv", show+"Season 02/Some Show S02E01.strm", 1080, 1000),
		file(showSpecial, "Some.Show.S00E01.mkv", show+"Season 00/Some Show S00E01.strm", 1080, 1000),
		file(homeClip, "Birthday.mp4", "Home/Birthday tg8.strm", 720, 60),
		file(homePhoto, "Beach.jpg", "Home/Beach tg9.jpg", 720, 0),
	}
	files[homePhoto-1].MIME = "image/jpeg"
	files[arrival-1].HasThumb = true
	return files
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Open(filepath.Join(dir, "catalog.db"))
	must(err)
	t.Cleanup(func() { cat.Close() })
	for _, f := range testFiles() {
		must(cat.Put(ctx, f))
	}
	must(cat.PutAttachment(ctx, media.Attachment{
		MessageID: 50, DocID: 9050, Size: int64(len(srtText)), FileName: "The.Matrix.1999.en.srt", ReplyTo: matrix4K,
	}))
	store := openTestStore(t, dir)
	user, err := store.CreateUser(ctx, testUser, testPassword, true)
	must(err)
	blocks, err := blockstore.Open(filepath.Join(dir, "cache"), 1<<30)
	must(err)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tg := telegram{subtitle: []byte(srtText)}
	titles := &fakeTMDB{}
	server, err := New(ctx, Options{
		Store: store, Files: []Files{cat}, Metadata: titles, ChannelID: testChannel, Languages: []string{"en"}, Log: log,
		Streams:   gateway.NewFileServer(gateway.NewEngine(blocks, tg, log), gateway.Options{}, log),
		Subtitles: &extsubs.Store{Dir: filepath.Join(dir, "subtitles"), Catalog: cat, Channel: tg, ChannelID: testChannel, Languages: []string{"en"}, Log: log},
		Thumbnail: func(context.Context, int) ([]byte, error) { return []byte("\xff\xd8\xff thumbnail"), nil },
		ImageDir:  filepath.Join(dir, "images"), LibraryDir: filepath.Join(dir, "library"),
	})
	must(err)
	must(server.RefreshMetadata(ctx))
	web := httptest.NewServer(server)
	t.Cleanup(web.Close)
	token, err := store.IssueToken(ctx, user.ID, Device{ID: "rig", Name: "Rig", Client: "Test", Version: "1"})
	must(err)
	return &rig{T: t, server: server, http: web, store: store, tmdb: titles, dir: dir, user: user, token: token}
}

func openTestStore(t *testing.T, dir string) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(dir, "kino.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func (r *rig) node(message int) *node {
	r.Helper()
	snap, err := r.server.lib.snapshot(r.Context())
	if err != nil {
		r.Fatal(err)
	}
	n := snap.files[fileKey{testChannel, message}]
	if n == nil {
		r.Fatalf("file %d is not in the library", message)
	}
	return n
}

// id is the item id of a file of the test library.
func (r *rig) id(message int) string {
	r.Helper()
	return r.node(message).ID
}

type reply struct {
	*http.Response
	body []byte
}

// send makes a request with these headers only.
func (r *rig) send(method, path, body string, headers map[string]string) reply {
	r.Helper()
	req, err := http.NewRequest(method, r.http.URL+path, strings.NewReader(body))
	if err != nil {
		r.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		r.Fatal(err)
	}
	return reply{res, raw}
}

// do sends a signed-in request and expects this status.
func (r *rig) do(status int, method, path, body string) reply {
	r.Helper()
	res := r.send(method, path, body, map[string]string{"X-Emby-Token": r.token})
	if res.StatusCode != status {
		r.Fatalf("%s %s answered %d, want %d: %s", method, path, res.StatusCode, status, res.body)
	}
	return res
}

func (r *rig) get(path string, into any) {
	r.Helper()
	decode(r.T, r.do(http.StatusOK, http.MethodGet, path, "").body, into)
}

func decode(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
}

func (r *rig) list(path string) queryResult[itemDTO] {
	r.Helper()
	var page queryResult[itemDTO]
	r.get(path, &page)
	return page
}

func names(items []itemDTO) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Name)
	}
	return strings.Join(out, ", ")
}

func (r *rig) wantNames(path, want string) {
	r.Helper()
	if got := names(r.list(path).Items); got != want {
		r.Errorf("%s listed %q, want %q", path, got, want)
	}
}

func (r *rig) item(id string) itemDTO {
	r.Helper()
	var item itemDTO
	r.get("/Users/"+r.user.ID+"/Items/"+id, &item)
	return item
}
