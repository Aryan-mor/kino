package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func client(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Client{Key: "secret-key", Base: srv.URL}
}

func TestFind(t *testing.T) {
	c := client(t, map[string]string{"/search/movie": `{"results":[
		{"id":1,"title":"Dune","release_date":"1984-12-14"},
		{"id":2,"title":"Dune","release_date":"2021-09-15"},
		{"id":3,"title":"Dune World","release_date":"2021-01-01"},
		{"id":4,"title":"Güzel","release_date":"2010-01-01"}]}`})
	for _, tc := range []struct {
		title string
		year  int
		id    int
		ok    bool
	}{
		{"Dune", 2021, 2, true},
		{"Dune", 2020, 2, true},
		{"Dune", 0, 1, false},
		{"Dune", 2000, 0, false},
		{"guzel", 0, 4, true},
		{"Nothing", 0, 0, false},
		{"...", 0, 0, false},
	} {
		id, ok, err := c.Find(context.Background(), tc.title, tc.year, false)
		if err != nil || ok != tc.ok || id != tc.id {
			t.Errorf("Find(%q, %d) = %d, %v, %v", tc.title, tc.year, id, ok, err)
		}
	}
}

func TestTitleAndSeason(t *testing.T) {
	c := client(t, map[string]string{
		"/tv/7":          `{"id":7,"name":"Show","first_air_date":"2020-02-03","genres":[{"name":"Drama"}],"external_ids":{"imdb_id":"tt7"}}`,
		"/tv/7/season/1": `{"name":"Season 1","episodes":[{"episode_number":2,"name":"Two","runtime":44,"still_path":"/s.jpg"}]}`,
	})
	title, err := c.Title(context.Background(), 7, true)
	if err != nil || title.Name != "Show" || title.IMDb != "tt7" || Year(title.Date) != 2020 || title.Genres[0] != "Drama" {
		t.Fatalf("%+v, %v", title, err)
	}
	s, err := c.Season(context.Background(), 7, 1)
	if err != nil || len(s.Episodes) != 1 || s.Episodes[0].Name != "Two" || s.Episodes[0].Minutes != 44 {
		t.Fatalf("%+v, %v", s, err)
	}
	if _, _, ok, err := c.ByTMDB(context.Background(), 99, true); ok || err != nil {
		t.Fatalf("a missing id gave %v, %v", ok, err)
	}
}

func TestErrorsHideTheKey(t *testing.T) {
	c := &Client{Key: "secret-key", Base: "http://127.0.0.1:1"}
	_, err := c.Title(context.Background(), 1, false)
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("err = %v", err)
	}
}

func TestListsNameTheKindAndLeavePeopleOut(t *testing.T) {
	film, show, person := `{"id":1,"title":"Film","release_date":"1999-01-02"}`, `{"id":2,"media_type":"tv","name":"Show"}`, `{"id":3,"media_type":"person","name":"Who"}`
	c := client(t, map[string]string{
		"/discover/movie":   `{"page":1,"total_pages":9000,"results":[` + film + `]}`,
		"/trending/all/day": `{"page":1,"total_pages":2,"results":[` + show + `,` + person + `]}`,
	})
	page, err := c.DiscoverMovies(context.Background(), View{})
	if err != nil || len(page.Results) != 1 || page.TotalPages != lastPage {
		t.Fatalf("%+v, %v", page, err)
	}
	if e := page.Results[0]; e.Series() || e.Kind != KindMovie || e.Label() != "Film" || e.Year() != 1999 {
		t.Errorf("film = %+v", e)
	}
	page, err = c.Trending(context.Background(), View{})
	if err != nil || len(page.Results) != 1 || !page.Results[0].Series() || page.Results[0].Label() != "Show" {
		t.Errorf("%+v, %v", page, err)
	}
	if page, err := c.Search(context.Background(), "  ", View{}); err != nil || len(page.Results) != 0 {
		t.Errorf("an empty search gave %+v, %v", page, err)
	}
	for asked, want := range map[int]string{-1: "1", 0: "1", 7: "7", 9999: "500"} {
		if got := (View{Page: asked}).values().Get("page"); got != want {
			t.Errorf("page %d became %s", asked, got)
		}
	}
}

func TestDetailsReadsThePage(t *testing.T) {
	c := client(t, map[string]string{"/tv/7": `{"id":7,"name":"Show","status":"Ended","seasons":[{"season_number":1,"episode_count":8}],
		"credits":{"cast":[{"id":5,"name":"Actor","character":"Hero"}]},"external_ids":{"imdb_id":"tt7","tvdb_id":70}}`})
	d, err := c.Details(context.Background(), 7, true, "en")
	if err != nil || !d.Series() || d.Name != "Show" || d.Status != "Ended" || d.Seasons[0].Episodes != 8 || d.Credits.Cast[0].Character != "Hero" || d.External.TVDB != 70 {
		t.Errorf("%+v, %v", d, err)
	}
	title, err := c.Title(context.Background(), 7, true)
	if err != nil || len(title.Seasons) != 1 || title.Seasons[0] != (SeasonSize{Number: 1, Episodes: 8}) {
		t.Errorf("%+v, %v", title, err)
	}
}

func TestDefaultAPIKeyFallbackAndOverride(t *testing.T) {
	if got := EffectiveKey(""); len(got) != 32 {
		t.Fatalf("expected 32-char default TMDB key, got length %d", len(got))
	}
	if got := EffectiveKey("  custom-key  "); got != "custom-key" {
		t.Fatalf("EffectiveKey override = %q, want custom-key", got)
	}
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Query().Get("api_key"))
		_, _ = w.Write([]byte("{\"id\":1,\"title\":\"Dune\"}"))
	}))
	defer srv.Close()
	defClient := New("")
	defClient.Base = srv.URL
	if _, err := defClient.Title(context.Background(), 1, false); err != nil {
		t.Fatalf("default client failed: %v", err)
	}
	customClient := New("user-override-key")
	customClient.Base = srv.URL
	if _, err := customClient.Title(context.Background(), 1, false); err != nil {
		t.Fatalf("custom client failed: %v", err)
	}
	if len(seen) != 2 || len(seen[0]) != 32 || seen[1] != "user-override-key" {
		t.Fatalf("unexpected api_key sequence (count=%d)", len(seen))
	}
}

func TestMetaUsesTheYearToChooseBetweenFilms(t *testing.T) {
	c := client(t, map[string]string{
		"/search/movie": `{"results":[
			{"id":1,"title":"Ebenezer","release_date":"1998-11-25"},
			{"id":2,"title":"Ebenezer","release_date":"2026-11-11"},
			{"id":4,"title":"Solo","release_date":"2010-01-01"}]}`,
		"/movie/2": `{"id":2,"title":"Ebenezer"}`,
		"/movie/4": `{"id":4,"title":"Solo"}`,
	})
	for _, tc := range []struct {
		title string
		year  int
		id    int
	}{
		{"Ebenezer", 2026, 2},
		{"Ebenezer", 0, 0},
		{"Solo", 1999, 4}, // a wrong year does not lose a unique title
	} {
		id, _, ok, err := c.Meta(context.Background(), tc.title, tc.year, false)
		if err != nil || id != tc.id || ok != (tc.id != 0) {
			t.Errorf("Meta(%q, %d) = %d, %v, %v", tc.title, tc.year, id, ok, err)
		}
	}
}
