package prepare

import (
	"path/filepath"
	"testing"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/events/eventstest"
	"github.com/Aryan-mor/kino/internal/jfapi"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

func TestARuleDecidesWhichFilesGetASubtitle(t *testing.T) {
	source := &local{}
	w, f := worker(t, source)
	bus, published := eventstest.Record(t)
	store, err := jfapi.OpenStore(filepath.Join(t.TempDir(), "kino.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	book, err := rules.Open(t.Context(), store.DB())
	if err != nil {
		t.Fatal(err)
	}
	w.Rules, w.Events = book, bus
	run := func() {
		t.Helper()
		if err := w.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	if err := book.Save(t.Context(), []rules.Rule{{Action: rules.FindSubtitle, When: rules.Conditions{Titles: rules.Series}}}); err != nil {
		t.Fatal(err)
	}
	run()
	if got, err := w.Catalog.Get(t.Context(), f.MessageID); err != nil || got.SubtitleOutcome != "" || source.calls != 0 {
		t.Fatalf("a film was handled: %+v, %v", got, err)
	}
	if m := w.meta(t.Context(), f); !m.NoTranslation {
		t.Error("a film is translated without a rule")
	}

	// The file still waits, so it is handled once a rule wants it.
	if err := book.Reset(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m := w.meta(t.Context(), f); m.NoTranslation {
		t.Error("the default rules do not translate")
	}
	run()
	run()
	got, err := w.Catalog.Get(t.Context(), f.MessageID)
	if err != nil || got.SubtitleOutcome != subtitles.OutcomeNotFound || source.calls != 1 {
		t.Fatalf("%+v, %v after %d searches", got, err, source.calls)
	}
	if e := published(); len(e) != 1 || e[0].Name != events.SubtitleMissing || e[0].File.MessageID != f.MessageID {
		t.Errorf("announced %+v", e)
	}
}
