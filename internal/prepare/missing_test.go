package prepare

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/subtitles"
)

type shared struct {
	file      *subtitles.SubFile
	forgotten int
}

func (s *shared) Lookup(_ context.Context, _ subtitles.Meta, _ string, machine bool, _ int) *subtitles.SubFile {
	if machine {
		return nil
	}
	return s.file
}

func (s *shared) Forget() time.Time {
	s.forgotten++
	return time.Time{}
}

func TestAnAnnouncedSubtitleMakesItsFileDue(t *testing.T) {
	w, _ := worker(t, &local{})
	source := &shared{}
	wanted := true
	w.Resolvers[0].Language, w.Resolvers[0].Shared = "fa", source
	w.Resolvers[0].Saved = func(context.Context, subtitles.Meta) bool { return wanted }
	missing := func() string {
		t.Helper()
		keys, err := w.MissingSubtitles(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var patterns []string
		for _, k := range keys {
			patterns = append(patterns, k.Pattern())
		}
		return fmt.Sprint(patterns)
	}
	due := func() int {
		t.Helper()
		files, err := w.Catalog.SubtitlesMissing(t.Context(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return len(files)
	}
	announce := func(tag string) {
		t.Helper()
		if err := w.SubtitlesAnnounced(t.Context(), []string{tag}); err != nil {
			t.Fatal(err)
		}
	}
	if got := missing(); got != "[]" {
		t.Fatalf("missing before the first check: %s", got)
	}
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The next check is a week away, and the file is missing its subtitle all the same.
	if got := missing(); got != "[#sub_tm_m_42_fa_*]" || due() != 0 {
		t.Fatalf("missing %s, %d due", got, due())
	}
	wanted = false
	if got := missing(); got != "[]" {
		t.Fatalf("missing for a title nobody wants: %s", got)
	}
	wanted = true

	announce("#sub_tm_m_42_de_s10")
	announce("#sub_tm_m_43_fa_s10")
	if due() != 0 {
		t.Fatal("another subtitle made the file due")
	}
	source.file = &subtitles.SubFile{Ext: ".srt", Text: persianSRT}
	announce("#sub_tm_m_42_fa_s10")
	if due() != 1 || source.forgotten != 3 {
		t.Fatalf("%d due, forgot %d times", due(), source.forgotten)
	}
	if err := w.Retry(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := missing(); got != "[]" {
		t.Errorf("still missing after it was found: %s", got)
	}
}
