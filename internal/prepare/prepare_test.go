package prepare

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

type window struct{}

func (window) BeginProbe(int) func() int { return func() int { return 1 } }

type local struct {
	file  *subtitles.SubFile
	err   error
	calls int
	meta  subtitles.Meta
}

func (l *local) Lookup(_ context.Context, m subtitles.Meta) (*subtitles.SubFile, error) {
	l.calls++
	l.meta = m
	return l.file, l.err
}

func worker(t *testing.T, source *local) (*Worker, media.File) {
	t.Helper()
	cat, err := catalog.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	f := media.File{
		MessageID: 3, ChannelID: 1, DocID: 9, Size: 10, MIME: "video/mp4", FileName: "Film.2020.mkv",
		Date: time.Unix(1, 0), RelPath: "Movies/Film (2020)/Film (2020).strm", DurationSeconds: 90,
	}
	if err := cat.Put(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Worker{
		Catalog: cat, Window: window{}, Log: log, StreamURL: func(int) string { return "http://x" },
		Store:     &extsubs.Store{Dir: t.TempDir(), Catalog: cat, Log: log},
		Resolvers: []*subtitles.Resolver{{Language: "en", Local: source}},
		Titles:    func(context.Context, media.File) IDs { return IDs{TMDB: 42, IMDb: "tt42"} },
	}, f
}

func TestSubtitleIsKeptWithoutFFprobe(t *testing.T) {
	source := &local{file: &subtitles.SubFile{Ext: ".srt", Text: "1\n00:01:15,000 --> 00:01:20,000\nHi\n"}}
	w, f := worker(t, source)
	for range 2 {
		if err := w.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if source.calls != 1 || source.meta.TMDB != 42 || source.meta.IMDb != "tt42" || source.meta.Year != 2020 {
		t.Fatalf("calls = %d, meta = %+v", source.calls, source.meta)
	}
	tracks, err := w.Store.List(context.Background(), f)
	if err != nil || len(tracks) != 1 || tracks[0].Language != "en" {
		t.Fatalf("%+v, %v", tracks, err)
	}
	got, err := w.Catalog.Get(context.Background(), f.MessageID)
	if err != nil || got.SubtitleOutcome != subtitles.OutcomeChannel || !got.ProbedAt.IsZero() || got.DurationSeconds != 90 {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestEveryLanguageIsLookedForOnItsOwn(t *testing.T) {
	english := &local{file: &subtitles.SubFile{Ext: ".srt", Text: "1\n00:01:15,000 --> 00:01:20,000\nHi\n"}}
	w, f := worker(t, english)
	german, persian := &local{err: errors.New("down")}, &local{}
	w.Resolvers = append(w.Resolvers, &subtitles.Resolver{Language: "de", Local: german}, &subtitles.Resolver{Language: "fa", Local: persian},
		&subtitles.Resolver{Language: "fr", Local: &local{}})
	w.Store.Beside = func(context.Context, media.File) ([]extsubs.Sidecar, error) {
		return []extsubs.Sidecar{{Name: ".fa.srt", Data: []byte("x")}, {Name: ".fr.forced.srt", Data: []byte("x")}}, nil
	}
	if err := w.Store.SaveProbe(f, subtitles.Inspection{Seconds: 90, Tracks: []subtitles.Track{{Kind: "audio", Index: 1, Language: "de"}}}); err != nil {
		t.Fatal(err)
	}
	outcome := func() string {
		t.Helper()
		if err := w.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := w.Catalog.Get(t.Context(), f.MessageID)
		if err != nil {
			t.Fatal(err)
		}
		return got.SubtitleOutcome
	}
	if got := outcome(); got != "en:channel de:audio fa:kept fr:not-found" {
		t.Errorf("outcome %q", got)
	}
	if german.calls != 0 || persian.calls != 0 {
		t.Errorf("looked for german %d times and for persian %d times", german.calls, persian.calls)
	}

	// Without german sound the search for it fails, and the english one is not repeated.
	if err := w.Store.SaveProbe(f, subtitles.Inspection{Seconds: 90}); err != nil {
		t.Fatal(err)
	}
	if err := w.Catalog.SetSubtitleOutcome(t.Context(), f.MessageID, ""); err != nil {
		t.Fatal(err)
	}
	if got := outcome(); got != "" || german.calls != 1 || english.calls != 1 {
		t.Errorf("outcome %q after %d german and %d english searches", got, german.calls, english.calls)
	}
	german.err = nil
	if got := outcome(); !strings.Contains(got, "de:not-found") || english.calls != 1 {
		t.Errorf("outcome %q after %d english searches", got, english.calls)
	}
}

func TestABrokenFileIsNotTriedForever(t *testing.T) {
	source := &local{err: errors.New("down")}
	w, _ := worker(t, source)
	for range 6 {
		if err := w.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if source.calls != maxFailures {
		t.Fatalf("%d tries", source.calls)
	}
}
