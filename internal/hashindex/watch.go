package hashindex

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/indexsubs"
)

const (
	// maxSubscriptions is what the index lets one sender hold. What does not fit is still searched on
	// the schedule.
	maxSubscriptions = 500
	// subtitleRoom is what the subtitles keep when the titles would take every subscription.
	subtitleRoom = 100
)

// Watcher keeps a subscription for every title somebody waits for and every subtitle that is missing,
// and tells when the index announces a file of one.
type Watcher struct {
	// Index is the username of the index bot.
	Index string
	Bots  indexsubs.Bots
	State indexsubs.State
	// Wanted lists the titles that may still get files.
	Wanted func(context.Context) ([]Title, error)
	// Announced hears of a title with new files. It must not block.
	Announced func(Title)
	// Subtitles lists the patterns of the missing subtitles, the most wanted first. Nil means none.
	// shortcut: links the index held before a subscription are found on the schedule of the subtitle
	// checks only, because a search at once would use up the daily quotas of the other providers.
	Subtitles func(context.Context) ([]string, error)
	// AnnouncedSubtitles hears the tags of announced links that are not of a title.
	AnnouncedSubtitles func(tags []string)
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
	if w.Subtitles == nil {
		return out, nil
	}
	subtitles, err := w.Subtitles(ctx)
	if err != nil {
		return nil, err
	}
	subtitles = unique(subtitles)
	out = out[:min(len(out), maxSubscriptions-min(len(subtitles), subtitleRoom))]
	return append(out, subtitles...), nil
}

// unique drops later repeats, which would count against the room of the subscriptions.
func unique(patterns []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(patterns, func(p string) bool {
		repeat := seen[p]
		seen[p] = true
		return repeat
	})
}

func (w *Watcher) hear(text string) {
	entries, err := parseNotice(text)
	if err != nil {
		w.Log.Warn("cannot read an announcement of the hashtag index", "err", err)
		return
	}
	w.Log.Info("the hashtag index announced new links", "count", len(entries))
	told := map[Title]bool{}
	var other []string
	for _, e := range entries {
		if w.Skip != nil && w.Skip(e.Channel) {
			continue
		}
		t, ok := titleOf(e.Tag)
		if !ok {
			other = append(other, e.Tag)
		} else if !told[t] {
			told[t] = true
			w.Announced(t)
		}
	}
	if len(other) > 0 && w.AnnouncedSubtitles != nil {
		w.AnnouncedSubtitles(other)
	}
}
