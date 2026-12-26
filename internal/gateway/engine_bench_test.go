package gateway

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/Aryan-mor/kino/internal/blockstore"
	"github.com/Aryan-mor/kino/internal/media"
)

type instant []byte

func (d instant) FetchBlock(context.Context, int, int64, int64, int64) ([]byte, error) { return d, nil }

func (d instant) FetchIn(context.Context, int64, int, int64, int64, int64) ([]byte, error) {
	return d, nil
}

// BenchmarkEngine measures what Kino itself adds to a read, with a Telegram that answers at once.
// `kino bench` cannot show this, because it reads from the pool directly.
func BenchmarkEngine(b *testing.B) {
	setup := func(b *testing.B) (*Engine, media.File) {
		store, err := blockstore.Open(b.TempDir(), 64<<20)
		if err != nil {
			b.Fatal(err)
		}
		b.SetBytes(media.BlockSize)
		b.ReportAllocs()
		return NewEngine(store, instant(make([]byte, media.BlockSize)), slog.New(slog.NewTextHandler(io.Discard, nil))),
			media.File{MessageID: 1, ChannelID: 5, DocID: 9, Size: 1 << 50}
	}
	b.Run("fetched", func(b *testing.B) {
		e, f := setup(b)
		for i := range b.N {
			if _, err := e.fetch(b.Context(), f, int64(i)); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cached", func(b *testing.B) {
		e, f := setup(b)
		for range b.N {
			if _, err := e.Block(b.Context(), f, 0); err != nil {
				b.Fatal(err)
			}
		}
	})
}
