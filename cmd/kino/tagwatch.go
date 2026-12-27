package main

import (
	"context"
	"log/slog"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/hashindex"
	"github.com/Aryan-mor/kino/internal/prepare"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// announcedRoom is how many announced titles can wait for the search. The rest keeps its schedule.
const announcedRoom = 64

// watchTags subscribes a library bot to the hashtags of what was requested and of the subtitles that
// are missing, so a title is searched and a subtitle fetched as soon as the index announces one. workers
// are those that find subtitles. Call it before the search runs and before the bots listen.
func watchTags(ctx context.Context, cfg config.Config, cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, asked *requestQueue, search *tgsearch.Service, workers []*prepare.Worker, log *slog.Logger) {
	if cfg.HashtagIndexBot == "" || cat == nil || pool == nil || asked == nil {
		return
	}
	announced := make(chan tgsearch.Query, announcedRoom)
	keeper := (&hashindex.Watcher{
		Subtitles: func(ctx context.Context) ([]string, error) {
			// Only a signed-in account can open an announced post.
			if users == nil || len(users.Views()) == 0 {
				return nil, nil
			}
			return missingPatterns(ctx, workers)
		},
		AnnouncedSubtitles: func(tags []string) {
			for _, w := range workers {
				if err := w.SubtitlesAnnounced(ctx, tags); err != nil && ctx.Err() == nil {
					log.Warn("cannot use an announced subtitle", "err", err)
				}
			}
		},
		Index: cfg.HashtagIndexBot, Bots: pool, State: cat, Log: log,
		Wanted: asked.followed, Skip: ownMirror(cat),
		Announced: func(t hashindex.Title) {
			select {
			case announced <- tgsearch.Query{TMDB: t.TMDB, Movie: t.Movie}:
			default:
			}
		},
	}).Keeper()
	search.Announced = announced
	keeper.Listen(ctx)
	go keeper.Run(ctx)
}

func missingPatterns(ctx context.Context, workers []*prepare.Worker) ([]string, error) {
	var out []string
	for _, w := range workers {
		keys, err := w.MissingSubtitles(ctx)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			out = append(out, k.Pattern())
		}
	}
	return out, nil
}

// followed lists the requested titles a new file may still be announced for.
func (q *requestQueue) followed(ctx context.Context) ([]hashindex.Title, error) {
	requests, err := q.queue.Followed(ctx)
	if err != nil {
		return nil, err
	}
	titles := make([]hashindex.Title, 0, len(requests))
	for _, r := range requests {
		titles = append(titles, hashindex.Title{TMDB: r.TMDB, Movie: r.Type == seerrapi.Movie})
	}
	return titles, nil
}
