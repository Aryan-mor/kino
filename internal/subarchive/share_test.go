package subarchive

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// documents keeps what was sent to a channel.
type documents struct {
	names []string
	data  map[int][]byte
}

func (d *documents) SendDocument(_ context.Context, name, _ string, data []byte, _ int) (int, error) {
	d.names = append(d.names, name)
	id := 100 + len(d.names)
	d.data[id] = data
	return id, nil
}

func (d *documents) Download(_ context.Context, id int, _, _ int64) ([]byte, error) {
	return d.data[id], nil
}

type fixedCaption string

func (c fixedCaption) SubtitleCaption(context.Context, media.File, string, sign.Track, bool) string {
	return string(c)
}

func shareRig(t *testing.T) (*Poster, *documents, *catalog.Catalog) {
	t.Helper()
	cat, err := catalog.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	channel := &documents{data: map[int][]byte{}}
	return &Poster{
		Catalog: cat, Channel: channel, Captions: fixedCaption("signed"), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Enabled: func(context.Context) bool { return true },
	}, channel, cat
}

func TestAFoundSubtitleIsPostedOnce(t *testing.T) {
	p, channel, cat := shareRig(t)
	// The episode is named only in the caption.
	video := media.File{MessageID: 10, DocID: 77, FileName: "video.mkv", Caption: "Show S01E02\n1080p"}
	result := subtitles.Result{Language: "fa", Outcome: subtitles.OutcomeTranslated, Text: "text", Format: "srt", Machine: true}
	for range 2 {
		p.Post(t.Context(), video, result)
	}
	result.Outcome, result.Machine = subtitles.OutcomeOnline, false
	p.Post(t.Context(), video, result)
	want := []string{
		"Show S01E02 1080p.kino-shared.machine-translated.fa.srt",
		"Show S01E02 1080p.kino-shared.fa.srt",
	}
	if len(channel.names) != 2 || channel.names[0] != want[0] || channel.names[1] != want[1] {
		t.Fatalf("posted %q", channel.names)
	}
	all, err := cat.Attachments(t.Context())
	if err != nil || len(all) != 2 || all[0].ReplyTo != 10 {
		t.Fatalf("attachments %+v, %v", all, err)
	}
}

func TestWhatIsNotPosted(t *testing.T) {
	found := subtitles.Result{Language: "fa", Outcome: subtitles.OutcomeOnline, Text: "text", Format: "srt"}
	video := media.File{MessageID: 10, FileName: "Film.2020.mkv"}
	for name, set := range map[string]func(*Poster, *subtitles.Result){
		"switched off":      func(p *Poster, _ *subtitles.Result) { p.Enabled = func(context.Context) bool { return false } },
		"from the channel":  func(_ *Poster, r *subtitles.Result) { r.Outcome = subtitles.OutcomeChannel },
		"nothing found":     func(_ *Poster, r *subtitles.Result) { r.Outcome, r.Text = subtitles.OutcomeNotFound, "" },
		"the post unsigned": func(p *Poster, _ *subtitles.Result) { p.Captions = fixedCaption("") },
	} {
		p, channel, _ := shareRig(t)
		result := found
		set(p, &result)
		p.Post(t.Context(), video, result)
		if len(channel.names) != 0 {
			t.Errorf("%s: posted %q", name, channel.names)
		}
	}
}

func TestASubtitleSomebodyMadeWinsOverAMachineTranslation(t *testing.T) {
	_, channel, cat := shareRig(t)
	const translated = "1\n00:00:01,000 --> 00:00:02,000\nاین ترجمهٔ ماشینی است و آدمی آن را ننوشته است\n"
	const written = "1\n00:00:01,000 --> 00:00:02,000\nاین زیرنویس را یک آدم برای این فیلم نوشته است\n"
	sub := subtitles.SharedSubtitle{Title: "Film", Language: "fa", Format: "srt", Machine: true}
	for id, one := range map[int]struct{ name, text string }{1: {sub.Name(), translated}, 2: {"Film.fa.srt", written}} {
		channel.data[id] = []byte(one.text)
		att := media.Attachment{MessageID: id, DocID: int64(id), FileName: one.name, ReplyTo: 10}
		if err := cat.PutAttachment(t.Context(), att); err != nil {
			t.Fatal(err)
		}
	}
	source := &ChannelSubs{Catalog: cat, Channel: channel, Language: "fa"}
	got, err := source.Lookup(t.Context(), subtitles.Meta{MessageID: 10})
	if err != nil || got == nil || got.Text != written {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := cat.DeleteAttachment(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	if got, err = source.Lookup(t.Context(), subtitles.Meta{MessageID: 10}); err != nil || got == nil || got.Text != translated {
		t.Fatalf("got %+v, %v", got, err)
	}
}
