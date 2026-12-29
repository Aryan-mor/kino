package subtitles

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A special is an episode of season 0. TMDB numbers films and series apart, so searching for one as a
// film with the id of its series finds what belongs to another title.
var special = Meta{TMDB: 7, Title: "Show", Season: 0, Episode: 3, Quality: "1080p", FileName: "Show.S00E03.mkv"}

func srtSaying(text string) string {
	return "1\n00:00:01,000 --> 00:00:02,000\n" + text + "\n"
}

// subdlSite stands in for SubDL. It has one pack, in one language only.
func subdlSite(t *testing.T, offered string, pack []byte) (*SubDL, *[]url.Values) {
	t.Helper()
	searched := &[]url.Values{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/subtitles" {
			_, _ = w.Write(pack)
			return
		}
		*searched = append(*searched, r.URL.Query())
		if r.URL.Query().Get("languages") != offered {
			_, _ = io.WriteString(w, `{"status":true,"subtitles":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":true,"subtitles":[{"release_name":"Show","url":"/pack.zip"}]}`)
	}))
	t.Cleanup(srv.Close)
	c := NewSubDL([]string{"key"})
	c.api, c.dl = srv.URL+"/subtitles", srv.URL
	return c, searched
}

func TestSubDLSearchesASpecialAsAnEpisodeOfSeasonZero(t *testing.T) {
	pack := zipOf(t, map[string][]byte{
		"Show.S01E03.srt": []byte(srtSaying("regular")),
		"Show.S00E03.srt": []byte(srtSaying("special")),
	})
	var translated string
	gemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		translated = string(body)
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"1. Hallo"}]}}]}`)
	}))
	defer gemini.Close()

	for offered, want := range map[string]string{"DE": "special", "EN": "Hallo"} {
		c, searched := subdlSite(t, offered, pack)
		r := &Resolver{Language: "de", SubDL: c, Saved: saved, Gemini: NewGemini("key")}
		r.Gemini.Base = gemini.URL
		got, err := r.FindReplacement(t.Context(), special, 0)
		if err != nil || got == nil || !strings.Contains(got.Text, want) {
			t.Fatalf("%s: got %+v, %v", offered, got, err)
		}
		for _, q := range *searched {
			if q.Get("type") != "tv" || q.Get("season_number") != "0" || q.Get("episode_number") != "3" {
				t.Errorf("%s: searched %v", offered, q)
			}
		}
	}
	if !strings.Contains(translated, "special") || strings.Contains(translated, "regular") {
		t.Errorf("translated %s", translated)
	}
}

func TestSubDLSearchesAFilmAsAFilm(t *testing.T) {
	c, searched := subdlSite(t, "DE", nil)
	r := &Resolver{Language: "de", SubDL: c, Saved: saved}
	if _, err := r.FindReplacement(t.Context(), Meta{TMDB: 7, Title: "Film"}, 0); err != nil {
		t.Fatal(err)
	}
	if len(*searched) != 1 {
		t.Fatalf("%d searches", len(*searched))
	}
	if q := (*searched)[0]; q.Get("type") != "movie" || q.Has("season_number") || q.Has("episode_number") {
		t.Errorf("searched %v", q)
	}
}

func openEpisodeItem(file, season, episode int, exact bool) string {
	return fmt.Sprintf(`{"attributes":{"language":"de","moviehash_match":%t,`+
		`"feature_details":{"season_number":%d,"episode_number":%d},"files":[{"file_id":%d}]}}`,
		exact, season, episode, file)
}

func TestOpenSubtitlesSearchesASpecialAsAnEpisodeOfSeasonZero(t *testing.T) {
	site := &openSite{
		hits: openEpisodeItem(1, 1, 3, true) + "," + openEpisodeItem(2, 0, 3, false),
		text: germanSRT,
	}
	c, film := site.client(t)
	m := special
	m.URL = film.URL
	r := &Resolver{Language: "de", OpenSubtitles: c, Saved: saved}
	if got, err := r.FindReplacement(t.Context(), m, 0); err != nil || got == nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	q := site.query
	if q.Get("parent_tmdb_id") != "7" || q.Get("season_number") != "0" || q.Get("episode_number") != "3" || q.Has("tmdb_id") {
		t.Errorf("searched %v", q)
	}
	if fmt.Sprint(site.downloads) != "[2]" {
		t.Errorf("downloads %v", site.downloads)
	}
}

func TestTelegramSearchesASpecialByItsEpisodeTag(t *testing.T) {
	remote := &fakeRemote{
		hits:  []RemoteHit{{Name: "a.srt", Caption: "#tm_tv_7_0_3_en_de 1080p", MessageID: 2}},
		files: map[int]string{2: srtSaying("Hallo")},
	}
	r := &Resolver{Language: "de", Remote: remote, Saved: saved}
	if got, err := r.FindReplacement(t.Context(), special, 0); err != nil || got == nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	if fmt.Sprint(remote.searched) != "[#tm_tv_7_0_3]" {
		t.Errorf("searched %v", remote.searched)
	}
}

func TestFindTakesASeriesPackForASpecial(t *testing.T) {
	p := &fakeProvider{
		results: map[string][]Pack{"tt9": {
			{Tag: "film", Title: "Show (2018)", IMDb: "tt9"},
			{Tag: "series", Title: "Show", IMDb: "tt9", Series: true},
		}},
		files: map[string][]SubFile{
			"film": {{Name: "Show.srt", Text: "film"}},
			"series": {
				{Name: "Show.S01E03.srt", Text: "regular"},
				{Name: "Show.S00E03.srt", Text: "special"},
			},
		},
	}
	got, err := Find(context.Background(), p, Query{IMDb: "tt9", Season: 0, Episode: 3, FileName: special.FileName})
	if err != nil || got == nil || got.Text != "special" {
		t.Fatalf("got %+v, %v", got, err)
	}
}
