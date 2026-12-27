package main

import (
	"context"
	"log/slog"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/hashindex"
	"github.com/Aryan-mor/kino/internal/seerrapi"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsearch"
)

// announcedRoom is how many announced titles can wait for the search. The rest keeps its schedule.
const announcedRoom = 64

// watchTags subscribes a library bot to the hashtags of what was requested, so a title is searched
// as soon as the index announces a file of it. Call it before the search runs and before the bots
// listen.
func watchTags(ctx context.Context, cfg config.Config, cat *catalog.Catalog, pool *tgpool.Pool, asked *requestQueue, search *tgsearch.Service, log *slog.Logger) {
	if cfg.HashtagIndexBot == "" || cat == nil || pool == nil || asked == nil {
		return
	}
	announced := make(chan tgsearch.Query, announcedRoom)
	keeper := (&hashindex.Watcher{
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
