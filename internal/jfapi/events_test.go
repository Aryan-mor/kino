package jfapi

import (
	"testing"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/events/eventstest"
)

func TestTheEndOfPlaybackIsAnnouncedOnce(t *testing.T) {
	r := newRig(t)
	bus, published := eventstest.Record(t)
	r.server.opts.Events = bus
	film := r.id(arrival)
	r.report("", film, 0)
	r.report("/Progress", film, 400)
	if got := published(); len(got) != 0 {
		t.Errorf("announced before the end: %+v", got)
	}
	for range 3 {
		r.report("/Stopped", film, 950)
	}
	got := published()
	if len(got) != 1 || got[0].Name != events.PlaybackFinished || got[0].UserID != r.user.ID || got[0].File.MessageID != arrival {
		t.Errorf("announced %+v", got)
	}
}
