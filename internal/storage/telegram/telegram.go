// Package telegram makes the channels Kino reads with its bots a storage backend.
package telegram

import (
	"context"
	"fmt"
	"io"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

// Fetcher reads one block of the main channel. *tgpool.Pool does.
type Fetcher interface {
	FetchBlock(ctx context.Context, messageID int, docID, block, size int64) ([]byte, error)
}

// ChannelFetcher is a Fetcher that reads other channels as well.
type ChannelFetcher interface {
	FetchIn(ctx context.Context, channelID int64, messageID int, docID, block, size int64) ([]byte, error)
}

// Backend reads files through a Fetcher.
type Backend struct {
	fetcher Fetcher
	// channels is nil when the fetcher knows the main channel only.
	channels ChannelFetcher
}

// New returns a Backend.
func New(f Fetcher) *Backend {
	channels, _ := f.(ChannelFetcher)
	return &Backend{fetcher: f, channels: channels}
}

// Key names a file of a channel. It holds all that a bot needs to read it.
func Key(f media.File) string {
	return fmt.Sprintf("%d/%d/%d/%d", f.ChannelID, f.MessageID, f.DocID, f.Size)
}

func parse(key string) (f media.File, err error) {
	if _, err := fmt.Sscanf(key, "%d/%d/%d/%d", &f.ChannelID, &f.MessageID, &f.DocID, &f.Size); err != nil {
		return f, fmt.Errorf("%w: %q", storage.ErrNotFound, key)
	}
	return f, nil
}

// Stat returns what the key says. It asks Telegram nothing.
func (b *Backend) Stat(_ context.Context, key string) (storage.Info, error) {
	f, err := parse(key)
	return storage.Info{Size: f.Size}, err
}

// Open returns the bytes block by block, as Telegram gives them. A block is read when it is needed.
func (b *Backend) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	f, err := parse(key)
	if err != nil {
		return nil, err
	}
	return &blocks{ctx: ctx, backend: b, file: f, pos: offset, end: min(offset+length, f.Size)}, nil
}

func (b *Backend) fetch(ctx context.Context, f media.File, block int64) ([]byte, error) {
	if b.channels != nil && f.ChannelID != 0 {
		return b.channels.FetchIn(ctx, f.ChannelID, f.MessageID, f.DocID, block, f.Size)
	}
	return b.fetcher.FetchBlock(ctx, f.MessageID, f.DocID, block, f.Size)
}

type blocks struct {
	ctx      context.Context
	backend  *Backend
	file     media.File
	pos, end int64
	left     []byte
}

func (r *blocks) Read(p []byte) (int, error) {
	if len(r.left) == 0 {
		if r.pos >= r.end {
			return 0, io.EOF
		}
		data, err := r.backend.fetch(r.ctx, r.file, r.pos/media.BlockSize)
		if err != nil {
			return 0, err
		}
		inside := r.pos % media.BlockSize
		if inside >= int64(len(data)) {
			return 0, io.ErrUnexpectedEOF
		}
		r.left = data[inside:min(int64(len(data)), inside+r.end-r.pos)]
	}
	n := copy(p, r.left)
	r.left = r.left[n:]
	r.pos += int64(n)
	return n, nil
}

func (r *blocks) Close() error { return nil }
