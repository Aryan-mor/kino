package indexer

import (
	"testing"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/events/eventstest"
)

func TestAFileIsAnnouncedOnce(t *testing.T) {
	r := newRig(t)
	bus, published := eventstest.Record(t)
	r.idx.Events = bus
	r.src.video(1, "Heat.1995.mkv", "tmdb 949")
	r.src.video(2, "song.mp3", "")
	r.src.video(3, "clip.mp4", "#home Birthday")
	r.idx.KeepUnmatched()
	for range 2 {
		if _, err := r.idx.Sync(t.Context(), FullWindow); err != nil {
			t.Fatal(err)
		}
	}
	all, err := r.cat.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := published()
	if len(got) != 3 || len(all) != 3 {
		t.Fatalf("%d files are listed, and these were announced: %+v", len(all), got)
	}
	for _, e := range got {
		if e.Name != events.FileAdded || e.File.RelPath == "" {
			t.Errorf("event = %+v", e)
		}
	}
	// A post with a new caption is added again, but it is the same file.
	if _, err := r.idx.Add(t.Context(), *r.src.msgs[1].File); err != nil {
		t.Fatal(err)
	}
	if again := published(); len(again) != 0 {
		t.Errorf("announced again: %+v", again)
	}
}
