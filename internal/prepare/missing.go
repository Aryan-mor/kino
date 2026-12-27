package prepare

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subindex"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// MissingSubtitles lists the shared subtitles that could fill a wanted title, those of the newest post
// first. Like Retry it may run beside Run, on a copy of the worker.
func (w *Worker) MissingSubtitles(ctx context.Context) ([]subindex.Key, error) {
	var out []subindex.Key
	err := w.eachMissing(ctx, func(_ media.File, _ subtitles.Meta, key subindex.Key) error {
		out = append(out, key)
		return nil
	})
	return out, err
}

// SubtitlesAnnounced makes the files that an announced subtitle may fill due now, for Retry. tags are
// the hashtags of the announced posts.
// shortcut: an announced file is looked at once, so one that cannot be read just then, or is being checked
// already, waits for its next scheduled check. Keep the announcement until a lookup answered if that happens often.
func (w *Worker) SubtitlesAnnounced(ctx context.Context, tags []string) error {
	// byPerson holds every announced subtitle, and whether a person made one of them.
	byPerson := map[string]bool{}
	for _, tag := range tags {
		if key, ok := subindex.ParseTag(tag); ok {
			byPerson[key.Prefix()] = byPerson[key.Prefix()] || !key.Machine
		}
	}
	if len(byPerson) == 0 {
		return nil
	}
	at := w.announceShared(slices.Collect(maps.Keys(byPerson)))
	return w.eachMissing(ctx, func(f media.File, m subtitles.Meta, key subindex.Key) error {
		person, ok := byPerson[key.Prefix()]
		if !ok || !person && m.NoTranslation {
			return nil
		}
		w.Log.Info("an announced subtitle may fill a file", "message", f.MessageID, "language", key.Language)
		return w.Catalog.RetrySubtitlesAt(ctx, f.MessageID, at)
	})
}

// announceShared tells the shared subtitles of the announcement, and returns when they can be read again.
func (w *Worker) announceShared(prefixes []string) time.Time {
	at := time.Now()
	for _, r := range w.Resolvers {
		if source, ok := r.Shared.(interface{ Announce([]string) time.Time }); ok {
			if resumes := source.Announce(prefixes); resumes.After(at) {
				at = resumes
			}
		}
	}
	return at
}

// eachMissing calls fn for every language a check found no subtitle for, of the files Retry would
// look at again, whether they are due or not.
func (w *Worker) eachMissing(ctx context.Context, fn func(media.File, subtitles.Meta, subindex.Key) error) error {
	if len(w.Resolvers) == 0 {
		return nil
	}
	files, err := w.Catalog.SubtitlesMissing(ctx, time.Now().AddDate(100, 0, 0))
	if err != nil {
		return err
	}
	for _, f := range files {
		m := w.Meta(ctx, f)
		if !w.wanted(ctx, m) || !w.searches(f) {
			continue
		}
		for _, r := range w.missing(f.SubtitleOutcome) {
			key := subindex.Key{TMDB: m.TMDB, Season: m.Season, Episode: m.Episode, Language: r.Language}
			if r.Shared == nil || key.Prefix() == "" {
				continue
			}
			if err := fn(f, m, key); err != nil {
				return err
			}
		}
	}
	return nil
}
