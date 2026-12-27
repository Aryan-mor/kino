package main

import (
	"context"
	"log/slog"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tgpool"
)

// shareStateKey is the switch of the panel in the catalog. It wins over SHARE_SUBTITLES.
const shareStateKey = "subtitles.share"

// sharedSubtitles posts found subtitles under their videos. It is nil without the shared library, where
// nobody could tell whose post a subtitle is.
func sharedSubtitles(cfg config.Config, cat *catalog.Catalog, pool *tgpool.Pool, hub *groupHub, log *slog.Logger) func(context.Context, media.File, subtitles.Result) {
	if !cfg.SignedLibrary {
		return nil
	}
	poster := &subarchive.Poster{
		Catalog: cat, Channel: pool, Captions: lazyForum{hub}, Log: log,
		Enabled: func(ctx context.Context) bool { return switchOn(ctx, cat, shareStateKey, cfg.ShareSubtitles) },
	}
	return poster.Post
}

// switchOn reads a switch of the panel, which the catalog keeps once somebody used it.
func switchOn(ctx context.Context, cat *catalog.Catalog, key string, fallback bool) bool {
	value, err := cat.StateValue(ctx, key)
	if err != nil || value == "" {
		return fallback
	}
	return value == "true" || value == "1"
}
