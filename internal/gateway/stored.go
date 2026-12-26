package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

// serveStored answers a request for a file that is not in Telegram, without the block cache. A file
// that was replaced since the last scan is served as it is now.
func (s *FileServer) serveStored(w http.ResponseWriter, r *http.Request, file media.File) {
	backend := s.backend(file)
	info, err := backend.Stat(r.Context(), file.Key)
	if errors.Is(err, storage.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.log.Error("cannot read a stored file", "file", file.FileName, "err", err)
		http.Error(w, "cannot read the file", http.StatusBadGateway)
		return
	}
	body := storage.NewReader(r.Context(), backend, file.Key, info.Size)
	defer body.Close()
	w.Header().Set("Content-Type", contentType(file))
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d"`, info.ModTime.UnixNano(), info.Size))
	http.ServeContent(w, r, "", info.ModTime, body)
}

func (s *FileServer) backend(file media.File) storage.Backend {
	if b := s.opts.Backends[file.Backend]; b != nil {
		return b
	}
	return missing{}
}

// missing stands for a backend that is not set up any more.
type missing struct{}

func (missing) Stat(context.Context, string) (storage.Info, error) {
	return storage.Info{}, storage.ErrNotFound
}

func (missing) Open(context.Context, string, int64, int64) (io.ReadCloser, error) {
	return nil, storage.ErrNotFound
}
