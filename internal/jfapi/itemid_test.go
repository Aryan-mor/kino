package jfapi

import (
	"context"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
)

type fixedFiles []media.File

func (f fixedFiles) All(context.Context) ([]media.File, error) { return f, nil }

// Watch progress, playlists and favourites hang on these ids. When this test fails, every user loses
// them with the update.
func TestItemIDsNeverChange(t *testing.T) {
	const channel = -1001234567890
	lib := &library{secret: []byte("a fixed secret"), sources: []Files{fixedFiles{
		{MessageID: 7, ChannelID: channel, DocID: 11, FileName: "a.mkv", RelPath: "Movies/Arrival (2016)/Arrival (2016).strm"},
		{MessageID: 8, ChannelID: channel, DocID: 12, FileName: "b.mkv", RelPath: "Shows/Some Show (2020)/Season 01/Some Show S01E02.strm"},
		{MessageID: 9, ChannelID: channel - 1, DocID: 13, FileName: "c.mp4", RelPath: "Home/Birthday tg9.strm"},
	}}}
	snap, err := lib.snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[fileKey]struct{ item, file string }{
		{channel, 7}:     {"b852ddda7869edbebf41cd43e2936e04", "50f2af017f01855a182c1c3485c92d2b"},
		{channel, 8}:     {"cea33c6da28a565d3600b8292f19333b", "1f95b17f3e9b7ce8fe054f59f84d8fa2"},
		{channel - 1, 9}: {"b06b59c101b9f6a1f14e78e5144c5874", "fb003fd8e02512a84d07bad13b72c0e6"},
	} {
		n := snap.files[key]
		if n == nil {
			t.Fatalf("message %d is not in the library", key.message)
		}
		if n.ID != want.item || n.Files[0].ID != want.file {
			t.Errorf(`message %d: {"%s", "%s"}`, key.message, n.ID, n.Files[0].ID)
		}
	}
}
