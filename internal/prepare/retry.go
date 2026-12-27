package prepare

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// newPost is how long subtitles for a new post are likely to appear any day.
const newPost = 30 * 24 * time.Hour

// limitPause is the rest after a limit was reached. A daily one then costs one try an hour.
const limitPause = time.Hour

// Retry looks again for the subtitles no earlier check found, for titles somebody wants. The other
// titles are left alone, because the providers and the translation have daily limits.
func (w *Worker) Retry(ctx context.Context) error {
	if len(w.Resolvers) == 0 || time.Now().Before(w.limited) {
		return nil
	}
	files, err := w.Catalog.SubtitlesMissing(ctx, time.Now())
	if err != nil {
		return err
	}
	return w.each(ctx, files, func(ctx context.Context, f media.File) error {
		if time.Now().Before(w.limited) {
			return nil
		}
		meta := w.Meta(ctx, f)
		if !w.wanted(ctx, meta) || !w.searches(f) {
			return nil
		}
		err := w.findSubtitles(ctx, f, meta)
		if until, ok := subtitles.QuotaOnly(err); ok {
			// Only this file waits. The others may need nothing that is used up.
			w.Log.Info("a missing subtitle waits for a daily quota", "message", f.MessageID, "why", err)
			return w.Catalog.RetrySubtitlesAt(ctx, f.MessageID, until)
		}
		if subtitles.SharedLimit(err) {
			w.limited = time.Now().Add(limitPause)
			w.Log.Info("the search for missing subtitles rests", "message", f.MessageID, "why", err)
			return nil
		}
		return err
	})
}

func (w *Worker) wanted(ctx context.Context, m subtitles.Meta) bool {
	saved := w.Resolvers[0].Saved // the same for every language
	return saved != nil && saved(ctx, m)
}

func retryAfter(posted time.Time) time.Duration {
	if time.Since(posted) < newPost {
		return 24 * time.Hour
	}
	return 7 * 24 * time.Hour
}

// The catalog keeps one outcome for a file: "online" with one language, and "fa:online en:audio" with
// two.

// missing returns the resolvers of the languages without a subtitle after an earlier check. Before
// the first check that is all of them.
func (w *Worker) missing(outcome string) []*subtitles.Resolver {
	if outcome == "" || len(w.Resolvers) == 1 {
		return w.Resolvers
	}
	past := strings.Fields(outcome)
	var out []*subtitles.Resolver
	for _, r := range w.Resolvers {
		if slices.Contains(past, r.Language+":"+subtitles.OutcomeNotFound) {
			out = append(out, r)
		}
	}
	return out
}

// summary puts the results of a check in place of the earlier ones.
func (w *Worker) summary(earlier string, results []subtitles.Result) string {
	if len(w.Resolvers) == 1 {
		return results[0].Outcome
	}
	outcomes := map[string]string{}
	for _, part := range strings.Fields(earlier) {
		code, outcome, _ := strings.Cut(part, ":")
		outcomes[code] = outcome
	}
	for _, r := range results {
		outcomes[r.Language] = r.Outcome
	}
	var parts []string
	for _, r := range w.Resolvers {
		parts = append(parts, r.Language+":"+outcomes[r.Language])
	}
	return strings.Join(parts, " ")
}
