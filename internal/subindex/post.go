package subindex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// Channel is the public channel this installation posts its subtitles to.
type Channel struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Title    string `json:"title"`
}

// Sender posts a document to a channel the bots are admins of.
type Sender interface {
	SendDocumentIn(ctx context.Context, channelID int64, name, caption string, data []byte) (int, error)
}

// Subtitle is one subtitle to share.
type Subtitle struct {
	Language string
	// Format is "srt" or "ass".
	Format  string
	Text    string
	Machine bool
}

// Poster posts subtitles to the channel of this installation. The posts wait in the catalog until
// the index has taken their links.
type Poster struct {
	// Channel is false until the user has made the channel.
	Channel func(ctx context.Context) (Channel, bool)
	Send    Sender
	Catalog *catalog.Catalog
	Log     *slog.Logger

	mu sync.Mutex
}

// Result posts one result of a subtitle check. What came from Telegram is not posted again, or
// installations would repost each other's files.
func (p *Poster) Result(ctx context.Context, m subtitles.Meta, res subtitles.Result) {
	switch res.Outcome {
	case subtitles.OutcomeOnline, subtitles.OutcomeTranslated:
		p.Post(ctx, m, Subtitle{Language: res.Language, Format: res.Format, Text: res.Text, Machine: res.Machine})
	}
}

// Post posts a subtitle of the video m describes, once. A failure is only logged, because this
// installation has the subtitle either way.
func (p *Poster) Post(ctx context.Context, m subtitles.Meta, sub Subtitle) {
	channel, ok := p.Channel(ctx)
	if !ok || sub.Text == "" || (sub.Format != "srt" && sub.Format != "ass") {
		return
	}
	key := Key{
		TMDB: m.TMDB, Season: m.Season, Episode: m.Episode,
		Language: sub.Language, Machine: sub.Machine, Size: m.Size,
	}
	tag := key.Tag()
	if tag == "" {
		return
	}
	if err := p.post(ctx, channel, tag, m, sub); err != nil {
		p.Log.Warn("cannot post a subtitle", "message", m.MessageID, "language", sub.Language, "err", err)
	}
}

func (p *Poster) post(ctx context.Context, channel Channel, tag string, m subtitles.Meta, sub Subtitle) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	sum := sha256.Sum256([]byte(tag + "\n" + sub.Text))
	hash := hex.EncodeToString(sum[:])
	if posted, err := p.Catalog.SubtitlePosted(ctx, hash); err != nil || posted {
		return err
	}
	name := subtitles.SharedSubtitle{
		Title: m.Title, Season: m.Season, Episode: m.Episode, Quality: m.Quality,
		Language: sub.Language, Format: sub.Format, Machine: sub.Machine,
	}.Name()
	caption := "💬 " + m.Title
	if sub.Machine {
		caption += "\n🤖 Machine translation"
	}
	id, err := p.Send.SendDocumentIn(ctx, channel.ID, name, caption+"\n"+tag, []byte(sub.Text))
	if err != nil {
		return err
	}
	p.Log.Info("subtitle posted", "message", m.MessageID, "language", sub.Language, "channel", "@"+channel.Username)
	return p.Catalog.AddSubtitlePost(ctx, catalog.SubtitlePost{Hash: hash, MessageID: id, Username: channel.Username, Tag: tag})
}
