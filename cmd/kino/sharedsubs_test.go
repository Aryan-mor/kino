package main

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
)

func TestSharingSubtitlesIsOffUntilSwitchedOn(t *testing.T) {
	cat, err := catalog.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if sharedSubtitles(config.Config{ShareSubtitles: true}, cat, nil, nil, log) != nil {
		t.Error("shared without the shared library")
	}
	for _, c := range []struct {
		stored         string
		fallback, want bool
	}{{"", false, false}, {"", true, true}, {"true", false, true}, {"false", true, false}} {
		if err := cat.SetStateValue(t.Context(), shareStateKey, c.stored); err != nil {
			t.Fatal(err)
		}
		if got := switchOn(t.Context(), cat, shareStateKey, c.fallback); got != c.want {
			t.Errorf("stored %q with %v: %v", c.stored, c.fallback, got)
		}
	}
}
