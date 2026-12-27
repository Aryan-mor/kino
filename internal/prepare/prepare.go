// Package prepare gets new files ready for playback without an external media server. It measures
// each video with ffprobe when there is one, and finds subtitles in the user's languages.
package prepare

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/extsubs"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

const (
	// maxFailures is how often one file is tried before it is left alone for failurePause. A daily quota
	// of a provider can be used up, and is there again the next day.
	maxFailures  = 3
	failurePause = 6 * time.Hour
)

// ProbeWindow marks a message as being probed, so the gateway pins what is read and does not take
// the read for somebody watching. The returned function reports how many blocks were read.
type ProbeWindow interface {
	BeginProbe(messageID int) (end func() int)
}

// IDs are the known ids of a film, or of the series of an episode.
type IDs struct {
	TMDB int
	IMDb string
}

// Worker prepares the files of one catalog.
type Worker struct {
	Catalog *catalog.Catalog
	Store   *extsubs.Store
	Window  ProbeWindow
	// Tools is nil without ffprobe. Videos then keep the running time Telegram reports.
	Tools *subtitles.Tools
	// Resolvers has one for each subtitle language, and none when no language is set.
	Resolvers []*subtitles.Resolver
	StreamURL func(messageID int) string
	// Open reads ranges of a file, for the English track a translation can start from. Nil leaves that
	// track out.
	Open func(ctx context.Context, f media.File) io.ReaderAt
	// Titles gives the ids a subtitle search is more exact with. It may be nil.
	Titles func(ctx context.Context, f media.File) IDs
	// Settings is the settings file. Picture sizes it excludes get no subtitle search.
	Settings string
	// Rules says which files get a subtitle. Nil means all of them.
	Rules *rules.Book
	// Share gets every subtitle that was found, so it can be posted under its video. It may be nil.
	Share func(ctx context.Context, f media.File, m subtitles.Meta, res subtitles.Result)
	// Events hears of files no subtitle was found for. It may be nil.
	Events *events.Bus
	Log    *slog.Logger

	failures map[int]failure
	// limited is until when Retry rests after a provider reported that its limit is reached.
	limited time.Time
}

type failure struct {
	count int
	last  time.Time
}

// Run handles every file with work left. One Worker is not safe for concurrent use, but a copy may run
// Retry at the same time.
func (w *Worker) Run(ctx context.Context) error {
	files, err := w.pending(ctx)
	if err != nil {
		return err
	}
	return w.each(ctx, files, w.one)
}

// each runs work on every file that did not fail too often lately.
func (w *Worker) each(ctx context.Context, files []media.File, work func(context.Context, media.File) error) error {
	if w.failures == nil {
		w.failures = map[int]failure{}
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		past := w.failures[f.MessageID]
		if past.count >= maxFailures {
			if time.Since(past.last) < failurePause {
				continue
			}
			past = failure{}
		}
		if err := work(ctx, f); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.failures[f.MessageID] = failure{past.count + 1, time.Now()}
			w.Log.Warn("cannot prepare a file", "message", f.MessageID, "err", err)
			continue
		}
		delete(w.failures, f.MessageID)
	}
	return nil
}

func (w *Worker) pending(ctx context.Context) ([]media.File, error) {
	switch {
	case len(w.Resolvers) > 0:
		return w.Catalog.Pending(ctx)
	case w.Tools != nil:
		return w.Catalog.Unprobed(ctx)
	}
	return nil, nil
}

func (w *Worker) one(ctx context.Context, f media.File) error {
	if w.Tools != nil && f.ProbedAt.IsZero() {
		if err := w.probe(ctx, &f); err != nil {
			return err
		}
	}
	if len(w.Resolvers) == 0 || f.SubtitleOutcome != "" || !w.searches(f) {
		return nil
	}
	return w.findSubtitles(ctx, f, w.Meta(ctx, f))
}

// searches reports that the settings and the rules want a subtitle for a file.
func (w *Worker) searches(f media.File) bool {
	return indexqual.LoadKeepsFile(w.Settings, f) && w.Rules.Wants(rules.FindSubtitle, f)
}

func (w *Worker) probe(ctx context.Context, f *media.File) error {
	end := w.Window.BeginProbe(f.MessageID)
	info, err := w.Tools.Inspect(ctx, w.StreamURL(f.MessageID))
	end()
	if err != nil {
		return err
	}
	if err := w.Store.SaveProbe(*f, info); err != nil {
		return err
	}
	if info.Seconds > 0 {
		f.DurationSeconds = info.Seconds
		if err := w.Catalog.SetDuration(ctx, f.MessageID, info.Seconds); err != nil {
			return err
		}
	}
	w.Log.Info("file probed", "message", f.MessageID, "tracks", len(info.Tracks), "minutes", info.Seconds/60)
	return w.Catalog.MarkProbed(ctx, f.MessageID, time.Now())
}

// findSubtitles looks for a subtitle in every language a check did not finish yet.
func (w *Worker) findSubtitles(ctx context.Context, f media.File, meta subtitles.Meta) error {
	info, err := w.inside(ctx, f)
	if err != nil {
		return err
	}
	meta.Sampled = f.SubtitleOutcome != ""
	meta.English = func(ctx context.Context) string { return w.english(ctx, f, info) }
	if meta.Have, err = w.offered(ctx, f); err != nil {
		return err
	}
	// What was found is kept also when another language failed, so it is not looked for again.
	results, failed := subtitles.ResolveAll(ctx, w.missing(f.SubtitleOutcome), meta, info)
	for _, res := range results {
		if res.Text == "" {
			continue
		}
		if err := w.Store.SaveResolved(f, res.Language, res.Format, res.Text, res.Machine); err != nil {
			return err
		}
		if w.Share != nil {
			w.Share(ctx, f, meta, res)
		}
	}
	if failed != nil {
		return failed
	}
	outcome := w.summary(f.SubtitleOutcome, results)
	w.Log.Info("subtitles checked", "message", f.MessageID, "outcome", outcome)
	if err := w.Catalog.SetSubtitleOutcome(ctx, f.MessageID, outcome); err != nil {
		return err
	}
	if !slices.ContainsFunc(results, func(r subtitles.Result) bool { return r.Outcome == subtitles.OutcomeNotFound }) {
		return nil
	}
	if f.SubtitleOutcome == "" {
		w.Events.Publish(events.Event{Name: events.SubtitleMissing, File: f})
	}
	if !w.wanted(ctx, meta) {
		return nil // The next check is due as soon as somebody wants the title.
	}
	return w.Catalog.RetrySubtitlesAt(ctx, f.MessageID, time.Now().Add(retryAfter(f.Date)))
}

// inside returns the tracks inside a video. Without ffprobe they are unknown, so only the name of the
// video can end a search.
func (w *Worker) inside(ctx context.Context, f media.File) (subtitles.Inspection, error) {
	if info, ok := w.Store.Probe(f); ok {
		return info, nil
	}
	if w.Tools == nil {
		return subtitles.Inspection{Seconds: f.DurationSeconds}, nil
	}
	if err := w.probe(ctx, &f); err != nil {
		return subtitles.Inspection{}, err
	}
	info, _ := w.Store.Probe(f)
	return info, nil
}

// offered lists the languages of the subtitles a player gets beside the video already.
func (w *Worker) offered(ctx context.Context, f media.File) ([]string, error) {
	tracks, err := w.Store.List(ctx, f)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range tracks {
		if !t.Forced {
			out = append(out, t.Language)
		}
	}
	return out, nil
}

// Meta describes a file for subtitle lookups.
func (w *Worker) Meta(ctx context.Context, f media.File) subtitles.Meta {
	p := naming.Parse(f.FileName, f.Caption)
	m := subtitles.Meta{
		MessageID: f.MessageID, Title: p.Title, Year: p.Year, Season: p.Season, Episode: p.Number,
		FileName: f.FileName, Caption: f.Caption, URL: w.StreamURL(f.MessageID), Size: f.Size,
		TMDB: p.TMDBID, Quality: subtitles.FileQuality(f.FileName, f.Caption),
		NoTranslation: !w.Rules.Wants(rules.TranslateSubtitle, f),
	}
	if w.Titles != nil {
		ids := w.Titles(ctx, f)
		m.IMDb = ids.IMDb
		if m.TMDB == 0 {
			m.TMDB = ids.TMDB
		}
	}
	return m
}
