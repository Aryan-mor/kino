package prepare

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/events/eventstest"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

const persianSRT = "1\n00:01:15,000 --> 00:01:20,000\nسلام\n"

func TestAMissingSubtitleIsLookedForAgainOnceTheTitleIsWanted(t *testing.T) {
	english, persian := &local{file: &subtitles.SubFile{Ext: ".srt", Text: persianSRT}}, &local{}
	w, f := worker(t, english)
	bus, published := eventstest.Record(t)
	w.Events = bus
	wanted := false
	saved := func(_ context.Context, m subtitles.Meta) bool { return wanted && m.TMDB == 42 }
	w.Resolvers[0].Saved = saved
	w.Resolvers = append(w.Resolvers, &subtitles.Resolver{Language: "fa", Local: persian, Saved: saved})
	step := func(name string, run func(context.Context) error, searches int, outcome string) {
		t.Helper()
		if err := run(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := w.Catalog.Get(t.Context(), f.MessageID)
		if err != nil || got.SubtitleOutcome != outcome || persian.calls != searches || english.calls != 1 {
			t.Fatalf("%s: outcome %q, %v after %d persian and %d english searches", name, got.SubtitleOutcome, err, persian.calls, english.calls)
		}
	}
	const missing = "en:channel fa:not-found"
	step("first check", w.Run, 1, missing)
	step("nobody wants it", w.Retry, 1, missing)
	wanted = true
	step("wanted", w.Retry, 2, missing)
	step("not due yet", w.Retry, 2, missing)
	if len(published()) != 1 {
		t.Errorf("announced %d times", len(published()))
	}

	if err := w.Catalog.RetrySubtitlesAt(t.Context(), f.MessageID, time.Now()); err != nil {
		t.Fatal(err)
	}
	persian.file = &subtitles.SubFile{Ext: ".srt", Text: persianSRT}
	step("found", w.Retry, 3, "en:channel fa:channel")
	step("done", w.Retry, 3, "en:channel fa:channel")
}

// twoMissing is a worker with two wanted files that no subtitle was found for.
func twoMissing(t *testing.T, source *local) *Worker {
	t.Helper()
	w, f := worker(t, source)
	w.Resolvers[0].Saved = func(context.Context, subtitles.Meta) bool { return true }
	other := f
	other.MessageID, other.DocID, other.RelPath = 4, 10, "Movies/Other (2020)/Other (2020).strm"
	if err := w.Catalog.Put(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{f.MessageID, other.MessageID} {
		if err := w.Catalog.SetSubtitleOutcome(t.Context(), id, subtitles.OutcomeNotFound); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func TestADailyQuotaOnlyHoldsItsOwnFile(t *testing.T) {
	source := &local{err: &subtitles.QuotaError{Provider: "provider", Until: time.Now().Add(time.Hour)}}
	w := twoMissing(t, source)
	if err := w.Retry(t.Context()); err != nil {
		t.Fatal(err)
	}
	due, err := w.Catalog.SubtitlesMissing(t.Context(), time.Now())
	if err != nil || source.calls != 2 || len(due) != 0 || !w.limited.IsZero() {
		t.Fatalf("%d searches, %d files due, resting until %v, %v", source.calls, len(due), w.limited, err)
	}
	later, err := w.Catalog.SubtitlesMissing(t.Context(), time.Now().Add(2*time.Hour))
	if err != nil || len(later) != 2 {
		t.Fatalf("%d files due after the quota is back, %v", len(later), err)
	}
}

func TestAReachedLimitEndsThePass(t *testing.T) {
	source := &local{}
	w := twoMissing(t, source)
	retry := func(searches, due int) {
		t.Helper()
		if err := w.Retry(t.Context()); err != nil {
			t.Fatal(err)
		}
		files, err := w.Catalog.SubtitlesMissing(t.Context(), time.Now())
		if err != nil || source.calls != searches || len(files) != due {
			t.Fatalf("%d searches and %d files due, %v", source.calls, len(files), err)
		}
	}
	source.err = fmt.Errorf("provider: %w", subtitles.ErrLimited)
	retry(1, 2)
	retry(1, 2)
	w.limited, source.err = time.Time{}, nil
	retry(3, 0)
}

func TestAFailureIsTriedAgainAfterAPause(t *testing.T) {
	source := &local{err: errors.New("quota")}
	w, f := worker(t, source)
	for range maxFailures + 1 {
		if err := w.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	w.failures[f.MessageID] = failure{maxFailures, time.Now().Add(-failurePause)}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if source.calls != maxFailures+1 || w.failures[f.MessageID].count != 1 {
		t.Errorf("%d searches, %+v", source.calls, w.failures)
	}
}

func TestTheWaitGrowsWithTheAgeOfAPost(t *testing.T) {
	fresh, old := retryAfter(time.Now()), retryAfter(time.Now().Add(-newPost))
	if fresh != 24*time.Hour || old != 7*24*time.Hour {
		t.Errorf("%v and %v", fresh, old)
	}
}

func englishSRT(line string) string {
	var b strings.Builder
	for i := range 8 {
		fmt.Fprintf(&b, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,000\n%s\n\n", i+1, i*10/60, i*10%60, (i*10+4)/60, (i*10+4)%60, line)
	}
	return b.String()
}

const (
	spoken    = "I never wanted you to find out about this in such a way."
	commented = "When we were shooting this scene the weather was terrible all day."
)

// translator answers like Gemini and records what it was asked.
func translator(t *testing.T) (g *subtitles.Gemini, asked *string) {
	t.Helper()
	asked = new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*asked += string(raw)
		var reply strings.Builder
		for i := range 8 {
			fmt.Fprintf(&reply, `%d. Hallo %d\n`, i+1, i)
		}
		fmt.Fprintf(w, `{"candidates":[{"content":{"parts":[{"text":"%s"}]}}]}`, reply.String())
	}))
	t.Cleanup(srv.Close)
	g = subtitles.NewGemini("key")
	g.Base = srv.URL
	return g, asked
}

func TestTheSubtitleThatCameWithAVideoIsTranslated(t *testing.T) {
	styled := "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
	for i := range 8 {
		styled += fmt.Sprintf("Dialogue: 0,0:0%d:%02d.00,0:0%d:%02d.00,Default,,0,0,0,,{\\i1}%s\n", i*10/60, i*10%60, (i*10+4)/60, (i*10+4)%60, spoken)
	}
	for name, sidecars := range map[string][]extsubs.Sidecar{
		"plain":  {{Name: ".forced.en.srt", Data: []byte(englishSRT("Forced."))}, {Name: ".en.srt", Data: []byte(englishSRT(spoken))}},
		"styled": {{Name: ".en.ass", Data: []byte(styled)}},
		"hollow": {{Name: ".en.srt", Data: []byte("1\n00:01:15,000 --> 00:01:20,000\nVisit our site\n")}},
	} {
		t.Run(name, func(t *testing.T) {
			w, f := worker(t, &local{})
			gemini, asked := translator(t)
			w.Resolvers[0].Language, w.Resolvers[0].Gemini = "de", gemini
			w.Resolvers[0].Saved = func(context.Context, subtitles.Meta) bool { return true }
			w.Store.Beside = func(context.Context, media.File) ([]extsubs.Sidecar, error) { return sidecars, nil }
			var shared []string
			w.Share = func(_ context.Context, _ media.File, _ subtitles.Meta, r subtitles.Result) {
				shared = append(shared, fmt.Sprint(r.Outcome, " ", r.Machine))
			}
			if err := w.Run(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := w.Catalog.Get(t.Context(), f.MessageID)
			if err != nil {
				t.Fatal(err)
			}
			if name == "hollow" {
				if got.SubtitleOutcome != subtitles.OutcomeNotFound || *asked != "" {
					t.Errorf("outcome %q, asked %q", got.SubtitleOutcome, *asked)
				}
				return
			}
			if got.SubtitleOutcome != subtitles.OutcomeTranslated || !strings.Contains(*asked, spoken) || strings.Contains(*asked, "Forced") {
				t.Errorf("outcome %q, asked %q", got.SubtitleOutcome, *asked)
			}
			if fmt.Sprint(shared) != "[translated true]" {
				t.Errorf("handed on to be shared: %v", shared)
			}
		})
	}
}

func TestTheTrackInsideAVideoIsTranslated(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=5:duration=80"}
	for i, line := range []string{commented, spoken} {
		path := filepath.Join(dir, fmt.Sprintf("%d.srt", i))
		if err := os.WriteFile(path, []byte(englishSRT(line)), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-i", path)
	}
	video := filepath.Join(dir, "film.mkv")
	args = append(args, "-map", "0:v", "-map", "1", "-map", "2", "-c:s", "srt", video)
	if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg cannot make the sample: %v %s", err, out)
	}
	file, err := os.Open(video)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	st, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}

	w, f := worker(t, &local{})
	f.Size = st.Size()
	if err := w.Catalog.Put(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	if err := w.Store.SaveProbe(f, subtitles.Inspection{Seconds: 80, Tracks: []subtitles.Track{
		{Kind: "subtitle", Index: 1, Codec: "subrip", Language: "en", Title: "Director's Commentary"},
		{Kind: "subtitle", Index: 2, Codec: "subrip"},
	}}); err != nil {
		t.Fatal(err)
	}
	gemini, asked := translator(t)
	w.Open = func(context.Context, media.File) io.ReaderAt { return file }
	w.Resolvers[0].Language, w.Resolvers[0].Gemini = "de", gemini
	w.Resolvers[0].Saved = func(context.Context, subtitles.Meta) bool { return true }
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*asked, spoken) || strings.Contains(*asked, commented) {
		t.Fatalf("asked to translate %q", *asked)
	}
	tracks, err := w.Store.List(t.Context(), f)
	if err != nil || len(tracks) != 1 || tracks[0].Language != "de" {
		t.Fatalf("%+v, %v", tracks, err)
	}
	if text, err := w.Store.Read(tracks[0]); err != nil || !strings.Contains(text, "00:01:10,000 --> 00:01:14,000\nHallo 7") {
		t.Errorf("%q, %v", text, err)
	}
}
