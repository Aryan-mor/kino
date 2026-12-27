package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/chanindex"
	"github.com/Aryan-mor/kino/internal/indexsubs"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsource"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// announcementsRoom is how many announcements can wait to be looked at. The daily read of the
// index finds the channels of any that do not fit.
const announcementsRoom = 32

// watchChannels subscribes a library bot to the channel index for each tab that has auto-add on,
// and returns what the index announces. Call it before the bots listen.
func watchChannels(ctx context.Context, index string, cat *catalog.Catalog, pool *tgpool.Pool, sources *tgsource.Service, news *newsfeed.Service, log *slog.Logger) <-chan []chanindex.Announced {
	announced := make(chan []chanindex.Announced, announcementsRoom)
	client := func(tg indexsubs.Talker) *chanindex.Client { return &chanindex.Client{Bot: index, TG: tg} }
	keeper := &indexsubs.Keeper{
		Index: index, Key: "chanindex.watch", Prefix: chanindex.NoticePrefix,
		Bots: pool, State: cat, Log: log,
		Wanted: func(ctx context.Context) ([]string, error) {
			tabs, err := autoTabs(ctx, sources, news)
			var tags []string
			for _, tab := range tabs {
				tags = append(tags, tab.tag)
			}
			return tags, err
		},
		Subscribe: func(ctx context.Context, tg indexsubs.Talker, tag string) error {
			return client(tg).Subscribe(ctx, tag)
		},
		Unsubscribe: func(ctx context.Context, tg indexsubs.Talker, tag string) error {
			return client(tg).Unsubscribe(ctx, tag)
		},
		Hear: func(text string) {
			items := chanindex.ParseNotice(text)
			log.Info("the channel index announced new channels", "count", len(items))
			select {
			case announced <- items:
			default:
			}
		},
	}
	keeper.Listen(ctx)
	go keeper.Run(ctx)
	return announced
}

// addAnnounced puts announced channels on the tabs that have auto-add on, by the same test as
// the daily read.
// shortcut: a channel that cannot be opened now waits for the daily read to come by it.
func addAnnounced(ctx context.Context, cat *catalog.Catalog, sources *tgsource.Service, news *newsfeed.Service, users *tguser.Manager, items []chanindex.Announced, log *slog.Logger) error {
	if users == nil {
		return nil
	}
	tabs, err := autoTabs(ctx, sources, news)
	if err != nil {
		return err
	}
	mine := ownMirror(cat)
	for _, tab := range tabs {
		listed, err := listedChannels(ctx, cat, tab.tag)
		if err != nil {
			return err
		}
		for _, ref := range announcedFor(items, tab.tag, listed, mine) {
			if addIfUseful(ctx, cat, sources, news, users, ref, tab, log) {
				log.Info("added an announced channel", "tag", tab.tag, "ref", ref)
			}
		}
	}
	return nil
}

// announcedFor lists the announced channels to open for a tab, each once.
func announcedFor(items []chanindex.Announced, tag string, listed []catalog.Source, mine func(string) bool) []string {
	var out []string
	for _, item := range items {
		if slices.Contains(item.Tags, tag) && !slices.Contains(out, item.Ref) && newToTab(item.Ref, listed, mine) {
			out = append(out, item.Ref)
		}
	}
	return out
}
