package gateway

import (
	"context"
	"errors"
	"io"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

const (
	// warmHead is how many blocks at the start of a file make a player start at once.
	warmHead = 6
	// warmTail covers the index that many files keep at their end.
	warmTail = 1
)

// Warm reads what a player asks for first into the cache. The blocks come one after another, so the
// film that plays now keeps its speed.
func (s *FileServer) Warm(ctx context.Context, f media.File) error {
	if f.Backend != "" {
		return nil
	}
	for _, block := range warmBlocks(f.Size) {
		if s.engine.store.Has(f.DocID, block) {
			continue
		}
		if _, err := s.engine.fetch(ctx, f, block); err != nil {
			return err
		}
	}
	return nil
}

func warmBlocks(size int64) []int64 {
	var out []int64
	count := (size + media.BlockSize - 1) / media.BlockSize
	for block := range count {
		if block < warmHead || block >= count-warmTail {
			out = append(out, block)
		}
	}
	return out
}

// Open reads parts of a file, one from Telegram through the cache.
func (s *FileServer) Open(ctx context.Context, f media.File) io.ReaderAt {
	if f.Backend != "" {
		return storage.NewReader(ctx, s.backend(f), f.Key, f.Size)
	}
	return &readerAt{ctx: ctx, engine: s.engine, file: f}
}

type readerAt struct {
	ctx    context.Context
	engine *Engine
	file   media.File
}

func (r *readerAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative position")
	}
	done := 0
	for done < len(p) {
		at := off + int64(done)
		if at >= r.file.Size {
			return done, io.EOF
		}
		block := at / media.BlockSize
		data, err := r.engine.Block(r.ctx, r.file, block)
		if err != nil {
			return done, err
		}
		inside := at - block*media.BlockSize
		if inside >= int64(len(data)) {
			return done, io.ErrUnexpectedEOF
		}
		done += copy(p[done:], data[inside:])
	}
	return done, nil
}
