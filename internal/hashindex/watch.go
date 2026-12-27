package hashindex

import (
	"context"
	"log/slog"
	"time"

	"github.com/Aryan-mor/kino/internal/indexsubs"
)

// maxSubscriptions is what the index lets one sender hold. The other titles are still searched on
// the schedule.
const maxSubscriptions = 500

// Watcher keeps a subscription for every title somebody waits for, and tells when the index
// announces a file of one.
type Watcher struct {
	// Index is the username of the index bot.
	Index string
	Bots  indexsubs.Bots
	State indexsubs.State
	// Wanted lists the titles that may still get files.
	Wanted func(context.Context) ([]Title, error)
	// Announced hears of a title with new files. It must not block.
	Announced func(Title)
	// Skip reports channels whose posts are not news, such as this library's own mirrors: what is
	// shared from here is announced back here.
	Skip func(channel string) bool
	Log  *slog.Logger
}

// Keeper keeps the subscriptions of the watcher.
func (w *Watcher) Keeper() *indexsubs.Keeper {
	client := func(tg indexsubs.Talker) *Client { return &Client{Bot: w.Index, TG: tg, Wait: 15 * time.Second} }
	return &indexsubs.Keeper{
		Index: w.Index, Key: "hashindex.watch", Prefix: NoticePrefix, Max: maxSubscriptions,
		Bots: w.Bots, State: w.State, Log: w.Log,
		Wanted: w.patterns,
		Subscribe: func(ctx context.Context, tg indexsubs.Talker, pattern string) error {
			return client(tg).Subscribe(ctx, pattern)
		},
		Unsubscribe: func(ctx context.Context, tg indexsubs.Talker, pattern string) error {
			return client(tg).Unsubscribe(ctx, pattern)
		},
		// Links the index already held are never announced, so a new one is searched once.
		Added: func(pattern string) {
			if t, ok := titleOf(pattern); ok {
				w.Announced(t)
			}
		},
		Hear: w.hear,
	}
}

func (w *Watcher) patterns(ctx context.Context) ([]string, error) {
	titles, err := w.Wanted(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(titles))
	for _, t := range titles {
		out = append(out, t.pattern())
	}
	return out, nil
}

func (w *Watcher) hear(text string) {
	entries, err := parseNotice(text)
	if err != nil {
		w.Log.Warn("cannot read an announcement of the hashtag index", "err", err)
		return
	}
	w.Log.Info("the hashtag index announced new links", "count", len(entries))
	told := map[Title]bool{}
	for _, e := range entries {
		if w.Skip != nil && w.Skip(e.Channel) {
			continue
		}
		if t, ok := titleOf(e.Tag); ok && !told[t] {
			told[t] = true
			w.Announced(t)
		}
	}
}
