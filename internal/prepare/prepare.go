// Package prepare gets new files ready for playback without an external media server. It measures
// each video with ffprobe when there is one, and finds a subtitle in the user's language.
package prepare

import (
	"context"
	"log/slog"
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

// maxFailures is how often one file is tried before it is left alone until the next start.
const maxFailures = 3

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
	// Resolver is nil when no subtitle language is set.
	Resolver  *subtitles.Resolver
	StreamURL func(messageID int) string
	// Titles gives the ids a subtitle search is more exact with. It may be nil.
	Titles func(ctx context.Context, f media.File) IDs
	// Settings is the settings file. Picture sizes it excludes get no subtitle search.
	Settings string
	// Rules says which files get a subtitle. Nil means all of them.
	Rules *rules.Book
	// Events hears of files no subtitle was found for. It may be nil.
	Events *events.Bus
	Log    *slog.Logger

	failures map[int]int
}

// Run handles every file with work left. It is not safe for concurrent use.
func (w *Worker) Run(ctx context.Context) error {
	files, err := w.pending(ctx)
	if err != nil {
		return err
	}
	if w.failures == nil {
		w.failures = map[int]int{}
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w.failures[f.MessageID] >= maxFailures {
			continue
		}
		if err := w.one(ctx, f); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.failures[f.MessageID]++
			w.Log.Warn("cannot prepare a file", "message", f.MessageID, "err", err)
			continue
		}
		delete(w.failures, f.MessageID)
	}
	return nil
}

func (w *Worker) pending(ctx context.Context) ([]media.File, error) {
	switch {
	case w.Resolver != nil:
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
	if w.Resolver == nil || f.SubtitleOutcome != "" || !indexqual.LoadKeepsFile(w.Settings, f) ||
		!w.Rules.Wants(rules.FindSubtitle, f) {
		return nil
	}
	return w.findSubtitle(ctx, f)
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

func (w *Worker) findSubtitle(ctx context.Context, f media.File) error {
	res, err := w.resolve(ctx, f)
	if err != nil {
		return err
	}
	if res.Text != "" {
		if err := w.Store.SaveResolved(f, w.Resolver.Language, res.Format, res.Text); err != nil {
			return err
		}
	}
	w.Log.Info("subtitle checked", "message", f.MessageID, "outcome", res.Outcome)
	if err := w.Catalog.SetSubtitleOutcome(ctx, f.MessageID, res.Outcome); err != nil {
		return err
	}
	if res.Outcome == subtitles.OutcomeNotFound {
		w.Events.Publish(events.Event{Name: events.SubtitleMissing, File: f})
	}
	return nil
}

func (w *Worker) resolve(ctx context.Context, f media.File) (subtitles.Result, error) {
	meta := w.meta(ctx, f)
	if w.Tools != nil {
		return w.Resolver.Resolve(ctx, meta)
	}
	// Without ffprobe the tracks inside the file are unknown, so only its name can end the search.
	d := subtitles.Decide(subtitles.Input{
		Language: w.Resolver.Language, FileName: f.FileName, Caption: f.Caption, Title: meta.Title, Online: true,
	})
	if !d.Fetch {
		return subtitles.Result{Outcome: d.Outcome}, nil
	}
	file, err := w.Resolver.FindReplacement(ctx, meta, f.DurationSeconds)
	if err != nil {
		return subtitles.Result{}, err
	}
	if file == nil {
		return subtitles.Result{Outcome: subtitles.OutcomeNotFound}, nil
	}
	return subtitles.Result{Outcome: subtitles.OutcomeOnline, Text: file.Text, Format: file.Ext}, nil
}

func (w *Worker) meta(ctx context.Context, f media.File) subtitles.Meta {
	p := naming.Parse(f.FileName, f.Caption)
	m := subtitles.Meta{
		MessageID: f.MessageID, Title: p.Title, Year: p.Year, Season: p.Season, Episode: p.Number,
		FileName: f.FileName, Caption: f.Caption, URL: w.StreamURL(f.MessageID),
		TMDB: p.TMDBID, Quality: subtitles.FileQuality(f.FileName, f.Caption),
		NoTranslation: !w.Rules.Wants(rules.TranslateSubtitle, f),
		BeginPin: func() func() {
			end := w.Window.BeginProbe(f.MessageID)
			return func() { end() }
		},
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
