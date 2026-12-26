package telegram

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

type pool struct {
	data  []byte
	asked []int64
	// in is the channel of the last read, or zero for the main one.
	in int64
}

func (p *pool) FetchBlock(_ context.Context, _ int, _, block, size int64) ([]byte, error) {
	p.asked, p.in = append(p.asked, block), 0
	return p.data[block*media.BlockSize : min((block+1)*media.BlockSize, size)], nil
}

func (p *pool) FetchIn(ctx context.Context, channel int64, message int, doc, block, size int64) ([]byte, error) {
	data, err := p.FetchBlock(ctx, message, doc, block, size)
	p.in = channel
	return data, err
}

type mainOnly struct{ p *pool }

func (m mainOnly) FetchBlock(ctx context.Context, message int, doc, block, size int64) ([]byte, error) {
	return m.p.FetchBlock(ctx, message, doc, block, size)
}

func TestOpenReadsOnlyTheBlocksOfARange(t *testing.T) {
	data := make([]byte, 3*media.BlockSize+100)
	for i := range data {
		data[i] = byte(i / 1000)
	}
	f := media.File{ChannelID: -1005, MessageID: 7, DocID: 9, Size: int64(len(data))}
	for _, tc := range []struct{ offset, length, blocks int64 }{
		{0, 10, 1}, {media.BlockSize - 5, 10, 2}, {2 * media.BlockSize, media.BlockSize, 1}, {3 * media.BlockSize, 1 << 40, 1}, {f.Size, 10, 0},
	} {
		p := &pool{data: data}
		body, err := New(p).Open(t.Context(), Key(f), tc.offset, tc.length)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(body)
		if err != nil || !bytes.Equal(got, data[tc.offset:min(tc.offset+tc.length, f.Size)]) {
			t.Errorf("%+v: wrong bytes (%d, %v)", tc, len(got), err)
		}
		if int64(len(p.asked)) != tc.blocks || (tc.blocks > 0 && p.in != f.ChannelID) {
			t.Errorf("%+v: blocks %v in channel %d", tc, p.asked, p.in)
		}
	}
	p := &pool{data: data}
	body, _ := New(mainOnly{p}).Open(t.Context(), Key(f), 0, 1)
	if _, err := io.ReadAll(body); err != nil || p.in != 0 {
		t.Errorf("a fetcher of one channel: %v", err)
	}
	if _, err := New(p).Open(t.Context(), "nonsense", 0, 1); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a wrong key: %v", err)
	}
}

// A block read costs one copy of 1 MiB more than asking the pool, which is far below its time on
// the network.
func BenchmarkOpen(b *testing.B) {
	f := media.File{ChannelID: 5, MessageID: 7, DocID: 9, Size: media.BlockSize}
	backend, into := New(&pool{data: make([]byte, media.BlockSize)}), make([]byte, media.BlockSize)
	b.SetBytes(media.BlockSize)
	for b.Loop() {
		body, _ := backend.Open(b.Context(), Key(f), 0, f.Size)
		if _, err := io.ReadFull(body, into); err != nil {
			b.Fatal(err)
		}
	}
}
