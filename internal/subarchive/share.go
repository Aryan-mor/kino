package subarchive

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// Captions writes the signed caption of a subtitle posted under a video. An empty one means the post of the
// video is not signed.
type Captions interface {
	SubtitleCaption(ctx context.Context, f media.File, hash string, track sign.Track, machine bool) string
}

// Poster puts the subtitles Kino found or translated under their videos, for everybody who reads the shared
// library.
type Poster struct {
	Catalog  *catalog.Catalog
	Channel  Channel
	Captions Captions
	// Enabled reports that the user turned posting on.
	Enabled func(ctx context.Context) bool
	Log     *slog.Logger
}

// Post posts one result of a subtitle check, when it is something the channel does not have. A failure is
// only logged, because this installation has the subtitle either way.
func (p *Poster) Post(ctx context.Context, f media.File, res subtitles.Result) {
	switch res.Outcome {
	case subtitles.OutcomeOnline, subtitles.OutcomeTelegram, subtitles.OutcomeTranslated:
	default:
		return
	}
	if res.Text == "" || !p.Enabled(ctx) {
		return
	}
	if err := p.post(ctx, f, res); err != nil {
		p.Log.Warn("cannot share a subtitle", "message", f.MessageID, "language", res.Language, "err", err)
	}
}

func (p *Poster) post(ctx context.Context, f media.File, res subtitles.Result) error {
	parsed := naming.Parse(f.FileName, f.Caption)
	shared := subtitles.SharedSubtitle{
		Title: parsed.Title, Season: parsed.Season, Episode: parsed.Number,
		Quality:  subtitles.FileQuality(f.FileName, f.Caption),
		Language: res.Language, Format: res.Format,
		Machine: res.Machine,
	}
	name := shared.Name()
	posted, err := p.Catalog.Attachments(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(posted, func(a media.Attachment) bool { return a.ReplyTo == f.MessageID && a.FileName == name }) {
		return nil
	}
	data := []byte(res.Text)
	track := sign.Track{Lang: res.Language, Codec: res.Format}
	caption := p.Captions.SubtitleCaption(ctx, f, sign.ArchiveHash(data), track, shared.Machine)
	if caption == "" {
		return nil
	}
	sent, err := p.Channel.SendDocument(ctx, name, caption, data, f.MessageID)
	if err != nil {
		return err
	}
	p.Log.Info("subtitle shared", "message", f.MessageID, "language", res.Language, "file", sent)
	return p.Catalog.PutAttachment(ctx, media.Attachment{
		MessageID: sent, FileName: name, ReplyTo: f.MessageID, Size: int64(len(data)),
	})
}
