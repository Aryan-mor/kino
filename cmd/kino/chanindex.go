package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/chanindex"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/hold"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsource"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// startChannelIndex connects to the channel index bot. The bot name defaults to tgChannelIndexBot.
// A library bot sends the messages. The signed-in account is the fallback when that bot cannot
// talk to other bots. It returns nil when that is turned off or neither sender exists.
func startChannelIndex(ctx context.Context, cfg config.Config, cat *catalog.Catalog, pool *tgpool.Pool, sources *tgsource.Service, news *newsfeed.Service, users *tguser.Manager, log *slog.Logger) *chanindex.Client {
	if cfg.ChannelIndexBot == "" || cat == nil || (pool == nil && users == nil) {
		return nil
	}
	idx := &chanindex.Client{Bot: cfg.ChannelIndexBot, TG: indexTalk(pool, users, log)}
	go watchChannelIndex(ctx, cat, idx, log)
	var announced <-chan []chanindex.Announced
	if pool != nil {
		announced = watchChannels(ctx, cfg.ChannelIndexBot, cat, pool, sources, news, log)
	}
	go autoAddChannels(ctx, cat, sources, news, users, idx, announced, log)
	go introduceChannels(ctx, cat, idx, log)
	log.Info("channel index on", "bot", "@"+cfg.ChannelIndexBot)
	return idx
}

// watchChannelIndex sends one upvote after a channel added from the index has brought in 3 files.
func watchChannelIndex(ctx context.Context, cat *catalog.Catalog, idx *chanindex.Client, log *slog.Logger) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if !hold.Stopped() {
			work, done := hold.Begin(ctx)
			err := voteReadyChannels(work, cat, idx, log)
			cancelled := work.Err() != nil
			done()
			if err != nil && ctx.Err() == nil && !cancelled {
				log.Warn("channel index vote", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-hold.Changed():
		}
	}
}

func voteReadyChannels(ctx context.Context, cat *catalog.Catalog, idx *chanindex.Client, log *slog.Logger) error {
	rows, err := cat.ChannelIndexPending(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Copied < 3 {
			continue
		}
		if err := idx.Vote(ctx, row.Ref, row.Tag, 1); err != nil {
			log.Warn("channel index vote", "ref", row.Ref, "err", err)
			continue
		}
		if err := cat.MarkChannelIndexVoted(ctx, row.Ref, row.Tag); err != nil {
			return err
		}
	}
	return nil
}
