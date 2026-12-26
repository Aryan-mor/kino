package subarchive

import (
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

func TestRulesLeaveOutFilesAndLanguages(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	cat, err := catalog.Open(filepath.Join(dir, "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	db, err := sql.Open("sqlite", filepath.Join(dir, "kino.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	book, err := rules.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	onlyFilms := []rules.Rule{{
		Action: rules.ExtractSubtitles, When: rules.Conditions{Titles: rules.Movies}, SkipLanguages: []string{"en"},
	}}
	if err := book.Save(ctx, onlyFilms); err != nil {
		t.Fatal(err)
	}

	const film, english, episode = 1, 2, 3
	names := map[int]string{film: "Heat.1995.mkv", english: "Arrival.2016.mkv", episode: "Some.Show.S01E02.mkv"}
	for id, name := range names {
		f := media.File{MessageID: id, DocID: int64(100 + id), Size: 1 << 20, FileName: name, RelPath: name + ".strm", Date: time.Unix(1, 0)}
		if err := cat.Put(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := cat.MarkProbed(ctx, id, time.Unix(2, 0)); err != nil {
			t.Fatal(err)
		}
	}
	track := func(index int, language string) subtitles.Track {
		return subtitles.Track{Kind: "subtitle", Index: index, Codec: "subrip", Language: language}
	}
	channel := &keptChannel{docs: map[int][]byte{}}
	w := &Worker{
		Catalog: cat, Channel: channel, Extractor: &fakeExtractor{}, StreamURL: strconv.Itoa, Rules: book,
		Probes: fakeProbes{
			film:    {Tracks: []subtitles.Track{track(2, "eng"), track(3, "fa"), track(4, "")}},
			english: {Tracks: []subtitles.Track{track(2, "en")}},
			episode: {Tracks: []subtitles.Track{track(2, "fa")}},
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	drain := func() {
		t.Helper()
		for did := true; did; {
			first, err := w.RunOnce(ctx)
			if err != nil {
				t.Fatal(err)
			}
			second, err := w.RunWhole(ctx)
			if err != nil {
				t.Fatal(err)
			}
			did = first || second
		}
	}
	state := func(id int) string {
		t.Helper()
		f, err := cat.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return f.ExtractState
	}
	drain()
	if len(channel.docs) != 1 {
		t.Fatalf("%d archives", len(channel.docs))
	}
	for _, data := range channel.docs {
		entries, err := Read(data)
		if err != nil || len(entries) != 2 || entries[0].Position != 3 || entries[1].Position != 4 {
			t.Errorf("archive holds %+v, %v", entries, err)
		}
	}
	if state(film) != media.ExtractDone || state(english) != media.ExtractNone || state(episode) != "" {
		t.Errorf("states = %q, %q, %q", state(film), state(english), state(episode))
	}

	// What a rule left out still waits.
	if err := book.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	drain()
	if len(channel.docs) != 2 || state(episode) != media.ExtractDone {
		t.Errorf("%d archives, the episode is %q", len(channel.docs), state(episode))
	}
}
