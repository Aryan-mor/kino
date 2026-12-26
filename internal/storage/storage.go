// Package storage reads files from where they are kept. Telegram is the first place, and folders of
// this computer are the second.
package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotFound is returned for a key that names no file.
var ErrNotFound = errors.New("the file is not in the storage")

// Info describes one file.
type Info struct {
	Size    int64
	ModTime time.Time
}

// Backend is one place that holds files. A key names a file inside it, and only the backend knows
// how the key is built.
type Backend interface {
	Stat(ctx context.Context, key string) (Info, error)
	// Open reads length bytes from offset on. A file that ends earlier gives fewer.
	Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
}

// Reader reads one file from any position. It is an io.ReadSeekCloser for one goroutine, and an
// io.ReaderAt for many.
type Reader struct {
	ctx     context.Context
	backend Backend
	key     string
	size    int64

	pos  int64
	body io.ReadCloser
}

// NewReader returns a Reader for a file of a known size. Nothing is opened before the first read.
func NewReader(ctx context.Context, b Backend, key string, size int64) *Reader {
	return &Reader{ctx: ctx, backend: b, key: key, size: size}
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		body, err := r.backend.Open(r.ctx, r.key, r.pos, r.size-r.pos)
		if err != nil {
			return 0, err
		}
		r.body = body
	}
	n, err := r.body.Read(p)
	r.pos += int64(n)
	if err == io.EOF && r.pos < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Seek implements io.Seeker.
func (r *Reader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.pos
	case io.SeekEnd:
		offset += r.size
	}
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	if offset != r.pos {
		_ = r.Close()
		r.pos = offset
	}
	return offset, nil
}

// ReadAt implements io.ReaderAt.
func (r *Reader) ReadAt(p []byte, offset int64) (int, error) {
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	want := min(int64(len(p)), r.size-offset)
	if want <= 0 {
		return 0, io.EOF
	}
	body, err := r.backend.Open(r.ctx, r.key, offset, want)
	if err != nil {
		return 0, err
	}
	defer body.Close()
	n, err := io.ReadFull(body, p[:want])
	if err == nil && want < int64(len(p)) {
		err = io.EOF
	}
	return n, err
}

// Close ends the reading.
func (r *Reader) Close() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
