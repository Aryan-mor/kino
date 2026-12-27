package prepare

import (
	"context"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

type sharedChannel struct{ text string }

func (c sharedChannel) SendDocument(context.Context, string, string, []byte, int) (int, error) {
	return 0, nil
}

func (c sharedChannel) Download(context.Context, int, int64, int64) ([]byte, error) {
	return []byte(c.text), nil
}

// Another installation that takes a shared machine translation keeps calling it one.
func TestASharedMachineTranslationKeepsItsLabel(t *testing.T) {
	w, f := worker(t, &local{})
	channel := sharedChannel{"1\n00:01:15,000 --> 00:01:20,000\nاین ترجمهٔ ماشینی است و آدمی آن را ننوشته است\n"}
	name := subtitles.SharedSubtitle{Title: "Film", Language: "fa", Format: "srt", Machine: true}.Name()
	att := media.Attachment{MessageID: 4, DocID: 40, FileName: name, ReplyTo: f.MessageID}
	if err := w.Catalog.PutAttachment(t.Context(), att); err != nil {
		t.Fatal(err)
	}
	w.Resolvers[0].Language = "fa"
	w.Resolvers[0].Local = &subarchive.ChannelSubs{Catalog: w.Catalog, Channel: channel, Language: "fa"}
	w.Store.Channel = channel
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	tracks, err := w.Store.List(t.Context(), f)
	if err != nil || len(tracks) != 1 || tracks[0].Title != "Machine translation" {
		t.Fatalf("tracks %+v, %v", tracks, err)
	}
}
