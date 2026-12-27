package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/localplay"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// openPlayed opens the library of videos that are played from folders of this computer. Its catalog
// is its own, so nothing that posts to a channel ever sees these files. The caller closes it.
func openPlayed(ctx context.Context, cfg config.Config, envPath string, log *slog.Logger) (*localplay.Service, error) {
	cat, err := catalog.Open(filepath.Join(cfg.DataDir, "local.db"))
	if err != nil {
		return nil, fmt.Errorf("open the catalog of local files: %w", err)
	}
	if _, err := cat.SwitchSubtitleLanguages(ctx, cfg.SubtitleLanguages...); err != nil {
		cat.Close()
		return nil, fmt.Errorf("subtitle language: %w", err)
	}
	svc := localplay.New(cat, cfg.LibraryDirs)
	svc.EnvPath, svc.Exclude, svc.Log = envPath, ownFolders(cfg), log
	return svc, nil
}

// ownFolders are the Telegram library of .strm files and this program's own data, which are never
// listed as videos of this computer.
func ownFolders(cfg config.Config) []string {
	var out []string
	for _, dir := range []string{cfg.LibraryDir, cfg.DataDir} {
		if abs, err := filepath.Abs(dir); err == nil {
			out = append(out, abs)
		}
	}
	return out
}

type noWindow struct{}

func (noWindow) BeginProbe(int) func() int { return func() int { return 0 } }

// runPlayed keeps that library up to date and gets its files ready, until ctx ends. They have a
// worker of their own, because the queue of the channel can take days.
func (o ownFiles) runPlayed(ctx context.Context, played *localplay.Service, streamBase, token string,
	share func(context.Context, media.File, subtitles.Meta, subtitles.Result), log *slog.Logger,
) {
	go played.Run(ctx)
	worker := *o.worker
	worker.Catalog, worker.Window = played.Cat, noWindow{}
	// These files are not in the channel, so there is nothing to post a subtitle under.
	worker.Share = share
	worker.Open = func(ctx context.Context, f media.File) io.ReaderAt {
		return storage.NewReader(ctx, played.Files, f.Key, f.Size)
	}
	worker.StreamURL = library.New("", streamBase, token, 0).StreamURL
	go retrySubtitles(ctx, ownFiles{worker: &worker, api: o.api}.retrier(), log)
	repeatWork(ctx, metadataEvery, func(work context.Context) {
		if err := worker.Run(work); err != nil && work.Err() == nil {
			log.Warn("cannot prepare the local files", "err", err)
		}
	})
}
