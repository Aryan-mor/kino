package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tguser"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

type channelFiles struct{ files []media.File }

func (c *channelFiles) All(context.Context) ([]media.File, error) { return c.files, nil }

// hashtagAccount is a Telegram account that finds files by their hashtag.
type hashtagAccount struct {
	hits   map[string][]tguser.SearchHit
	copied []int
}

func (h *hashtagAccount) SearchHashtag(_ context.Context, tag string) ([]tguser.SearchHit, error) {
	return h.hits[tag], nil
}
func (h *hashtagAccount) InReady(context.Context, string) (bool, error) { return false, nil }
func (h *hashtagAccount) Copy(_ context.Context, _ tguser.SourceRef, ids []int) error {
	h.copied = append(h.copied, ids...)
	return nil
}

func newTestQueue(t *testing.T, titles *tmdb.Client) (*seerrapi.Service, *requestQueue) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	accounts, err := jfapi.OpenStore(filepath.Join(t.TempDir(), "kino.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { accounts.Close() })
	server, err := jfapi.New(t.Context(), jfapi.Options{Store: accounts, Files: []jfapi.Files{&channelFiles{}}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := seerrapi.New(t.Context(), seerrapi.Options{Accounts: accounts, Users: server, Library: server, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	asked := newRequestQueue(queue, titles, log)
	queue.OnRequest(asked.search)
	return queue, asked
}

func waitStatus(t *testing.T, queue *seerrapi.Service, tmdbID int, want seerrapi.Status) seerrapi.Request {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		all, err := queue.Requests(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range all {
			if r.TMDB == tmdbID && r.Status == want {
				return r
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("title %d never became %s: %+v", tmdbID, want, all)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestARequestIsSearchedOnTelegramAtOnce(t *testing.T) {
	queue, asked := newTestQueue(t, nil)
	asked.ready = func() bool { return true }
	account := &hashtagAccount{hits: map[string][]tguser.SearchHit{
		"#tm_m_603": {{ChannelID: 4, MessageID: 15, Caption: "The Matrix\n#tm_m_603", Video: true, Size: 30}},
	}}
	search := &tgsearch.Service{
		TG: account, Requests: asked, Hurry: asked.hurry, Report: asked.report,
		Limits: tgsearch.Limits{QueryGap: time.Millisecond},
	}
	go search.Run(t.Context())

	for _, id := range []int{603, 604} {
		if _, err := queue.Create(t.Context(), seerrapi.NewRequest{Type: seerrapi.Movie, TMDB: id}); err != nil {
			t.Fatal(err)
		}
	}
	if r := waitStatus(t, queue, 604, seerrapi.Failed); r.Message == "" {
		t.Error("a failed request does not say why")
	}
	// A copied file is only available once the library has it.
	waitStatus(t, queue, 603, seerrapi.Searching)
}

func TestRequestsWaitWithoutAnAccount(t *testing.T) {
	queue, asked := newTestQueue(t, nil)
	if _, err := queue.Create(t.Context(), seerrapi.NewRequest{Type: seerrapi.Movie, TMDB: 603}); err != nil {
		t.Fatal(err)
	}
	queries, err := asked.Queries(t.Context())
	if err != nil || len(queries) != 0 {
		t.Fatalf("%+v, %v", queries, err)
	}
	waitStatus(t, queue, 603, seerrapi.Pending)
}

func TestARequestIsSearchedWithItsDetails(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"id":4,"title":"Spirited Away","original_title":"Sen to Chihiro","release_date":"2001-07-20","runtime":125,"external_ids":{"imdb_id":"tt0245429"}}`))
	}))
	defer srv.Close()
	queue, asked := newTestQueue(t, &tmdb.Client{Key: "k", Base: srv.URL})
	asked.ready = func() bool { return true }
	if _, err := queue.Create(t.Context(), seerrapi.NewRequest{Type: seerrapi.Movie, TMDB: 4}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		queries, err := asked.Queries(t.Context())
		if err != nil || len(queries) != 1 {
			t.Fatalf("%+v, %v", queries, err)
		}
		q := queries[0]
		if !q.Request || !q.Movie || q.Title != "Spirited Away" || q.AltTitle != "Sen to Chihiro" || q.Year != 2001 ||
			q.Runtime != 125 || q.IMDb != "tt0245429" || q.Release.IsZero() {
			t.Fatalf("query = %+v", q)
		}
	}
	if calls != 1 {
		t.Errorf("TMDB was asked %d times", calls)
	}
}

func TestASeriesIsSearchedForWhatItLacks(t *testing.T) {
	q := queryOf(seerrapi.Request{Type: seerrapi.TV, TMDB: 5, Progress: seerrapi.Progress{
		Wanted: []int{2}, Asked: []int{1, 2}, Had: map[seerrapi.Episode]bool{{Season: 2, Number: 1}: true},
		Back: []seerrapi.Episode{{Season: 1, Number: 4}},
	}})
	want := tgsearch.Query{
		TMDB: 5, Request: true, Seasons: []int{2}, Asked: []int{1, 2}, Had: map[tgsearch.Episode]bool{{Season: 2, Number: 1}: true},
		Back: []tgsearch.Episode{{Season: 1, Number: 4}},
	}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query = %+v", q)
	}
}

func TestASearchThatLeftFilesOutSaysSo(t *testing.T) {
	status, message := requestState(tgsearch.LeftOut)
	if status != seerrapi.Failed || !strings.Contains(message, "quality your settings leave out") {
		t.Fatalf("%v, %q", status, message)
	}
}
