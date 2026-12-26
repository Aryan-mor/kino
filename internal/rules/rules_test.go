package rules

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/media"
)

var (
	film    = media.File{MessageID: 1, FileName: "Heat.1995.1080p.mkv", MIME: "video/x-matroska"}
	episode = media.File{MessageID: 2, FileName: "Some.Show.S01E02.720p.mkv", MIME: "video/x-matroska"}
	unsized = media.File{MessageID: 3, FileName: "Arrival.2016.mkv", MIME: "video/x-matroska"}
	home    = media.File{MessageID: 4, FileName: "clip.mp4", MIME: "video/mp4", Caption: "#home Birthday"}
	every   = []media.File{film, episode, unsized, home}
)

func openBook(t *testing.T, path string) *Book {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	b, err := Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWithoutOwnRulesEverythingIsDone(t *testing.T) {
	opened := openBook(t, filepath.Join(t.TempDir(), "kino.db"))
	for name, book := range map[string]*Book{"none": nil, "fresh": opened} {
		for _, f := range every {
			for _, a := range actions {
				if !book.Wants(a.Action, f) {
					t.Errorf("%s: %s is not done for message %d", name, a.Action, f.MessageID)
				}
			}
			if !book.KeepsTrack(f, "en") || !book.KeepsTrack(f, "") {
				t.Errorf("%s: a track of message %d is left out", name, f.MessageID)
			}
		}
	}
	// The defaults can be saved as they are.
	if err := opened.Save(t.Context(), Defaults()); err != nil {
		t.Error(err)
	}
}

func TestConditions(t *testing.T) {
	for _, c := range []struct {
		when Conditions
		want []media.File
	}{
		{Conditions{}, every},
		{Conditions{Titles: Movies}, []media.File{film, unsized}},
		{Conditions{Titles: Series}, []media.File{episode}},
		{Conditions{Qualities: []string{"1080", "4k"}}, []media.File{film}},
		{Conditions{Titles: Series, Qualities: []string{"1080"}}, nil},
	} {
		var got []int
		for _, f := range every {
			if c.when.match(f) {
				got = append(got, f.MessageID)
			}
		}
		var want []int
		for _, f := range c.want {
			want = append(want, f.MessageID)
		}
		if len(got) != len(want) || (len(got) > 0 && got[0] != want[0]) {
			t.Errorf("%+v picks %v, want %v", c.when, got, want)
		}
	}
}

func TestOwnRulesReplaceTheDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kino.db")
	book := openBook(t, path)
	err := book.Save(t.Context(), []Rule{
		{Action: ExtractSubtitles, When: Conditions{Titles: Movies}, SkipLanguages: []string{"ger", "de", "fr"}},
		{Action: ExtractSubtitles, When: Conditions{Qualities: []string{"1080"}}, SkipLanguages: []string{"fr"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Another start reads the same rules.
	for _, b := range []*Book{book, openBook(t, path)} {
		if b.Wants(FindSubtitle, film) || !b.Wants(ExtractSubtitles, film) || b.Wants(ExtractSubtitles, episode) {
			t.Error("the wrong actions are done")
		}
		// One rule leaves German out of films, the other takes it from this size.
		if b.KeepsTrack(unsized, "de") || !b.KeepsTrack(film, "de") || b.KeepsTrack(film, "fr") || !b.KeepsTrack(unsized, "") {
			t.Error("the wrong languages are taken")
		}
		list, own := b.List()
		if !own || len(list) != 2 || list[0].Event != events.FileAdded || strings.Join(list[0].SkipLanguages, ",") != "de,fr" {
			t.Errorf("rules = %+v, own = %v", list, own)
		}
	}
	if err := book.Save(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if b := openBook(t, path); b.Wants(ExtractSubtitles, film) {
		t.Error("an empty list came back as the defaults")
	}
	if err := book.Reset(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b := openBook(t, path); !b.Wants(FindSubtitle, film) || !book.Wants(FindSubtitle, film) {
		t.Error("the defaults did not come back")
	}
}

func TestAWrongRuleIsRefused(t *testing.T) {
	book := openBook(t, filepath.Join(t.TempDir(), "kino.db"))
	for name, r := range map[string]Rule{
		"action":   {Action: "delete_file"},
		"event":    {Action: FindSubtitle, Event: events.PlaybackFinished},
		"titles":   {Action: FindSubtitle, When: Conditions{Titles: "music"}},
		"size":     {Action: FindSubtitle, When: Conditions{Qualities: []string{"999"}}},
		"language": {Action: ExtractSubtitles, SkipLanguages: []string{"xx1"}},
		"skip":     {Action: FindSubtitle, SkipLanguages: []string{"en"}},
	} {
		if err := book.Save(t.Context(), []Rule{{Action: FindSubtitle}, r}); !errors.Is(err, ErrRule) || !strings.Contains(err.Error(), "rule 2") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := book.Save(t.Context(), make([]Rule, maxRules+1)); !errors.Is(err, ErrRule) {
		t.Errorf("too many: %v", err)
	}
	if _, own := book.List(); own {
		t.Error("a refused list was kept")
	}
}

func TestPanel(t *testing.T) {
	panel := &Panel{Book: openBook(t, filepath.Join(t.TempDir(), "kino.db")), Ready: map[Action]bool{FindSubtitle: true}}
	mux := http.NewServeMux()
	panel.Mount(mux, "/panel", func(h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, body string, code int) (v view) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/panel/rules", strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("%s %s answered %d: %s", method, body, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := call("GET", "", 200); v.Own || len(v.Rules) != 3 || len(v.Actions) != 3 || !v.Actions[0].Ready || v.Actions[2].Ready {
		t.Errorf("%+v", v)
	}
	call("POST", `{}`, 400)
	call("POST", `{"rules":[{"action":"nope"}]}`, 400)
	if v := call("POST", `{"rules":[{"action":"find_subtitle","when":{"titles":"series"}}]}`, 200); !v.Own || len(v.Rules) != 1 {
		t.Errorf("%+v", v)
	}
	if v := call("POST", `{"rules":[]}`, 200); !v.Own || len(v.Rules) != 0 {
		t.Errorf("%+v", v)
	}
	if v := call("DELETE", "", 200); v.Own || len(v.Rules) != 3 {
		t.Errorf("%+v", v)
	}
}
