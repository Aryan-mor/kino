package gateway

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/storage"
)

// FileLookup returns catalog entries.
type FileLookup interface {
	Get(ctx context.Context, messageID int) (media.File, error)
}

// Options configures the HTTP handler.
type Options struct {
	Token     string
	ChannelID int64
	// HomeChannelID is the personal channel. Zero means that library is off.
	HomeChannelID int64
	// HomeFiles is the catalog of the personal channel. Nil with a home channel id refuses those streams.
	HomeFiles FileLookup
	// LocalFiles is the catalog of the files that are not in Telegram. Their channel is zero. It may be nil.
	LocalFiles FileLookup
	// Backends are the places other than Telegram, by the name in media.File.
	Backends  map[string]storage.Backend
	Readahead int
	// BackgroundBytesPerSecond limits requests marked with BackgroundHeader.
	BackgroundBytesPerSecond int64
	// Live resolves a message that is not in the catalog yet, so a probe can read an inbox file.
	Live func(ctx context.Context, messageID int) (media.File, error)
}

// BackgroundHeader marks a request as background work. It matches the header the subtitle
// extraction sends.
const BackgroundHeader = "X-Jftg-Background"

// ShortRead is the BackgroundHeader value of a short automatic read, such as listing the tracks of
// a new file. It keeps its speed, but it does not count as somebody watching.
const ShortRead = "short"

// Handler returns the gateway routes. Request paths hold the secret token, so nothing
// here logs a path.
func Handler(e *Engine, files FileLookup, o Options, log *slog.Logger) http.Handler {
	s := &server{FileServer: NewFileServer(e, o, log), files: files}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /s/{token}/{channel}/{message}", s.stream)
	return mux
}

// FileServer streams catalog files over HTTP with byte ranges. The caller decides who may read.
type FileServer struct {
	engine *Engine
	opts   Options
	log    *slog.Logger
}

// NewFileServer returns a FileServer. Only the backends, read-ahead and background speed of o are used.
func NewFileServer(e *Engine, o Options, log *slog.Logger) *FileServer {
	return &FileServer{engine: e, opts: o, log: log}
}

type server struct {
	*FileServer
	files FileLookup
}

func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(s.opts.Token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	channel, err1 := strconv.ParseInt(r.PathValue("channel"), 10, 64)
	messageID, err2 := strconv.Atoi(r.PathValue("message"))
	files := s.files
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	switch channel {
	case s.opts.ChannelID:
	case 0:
		if s.opts.LocalFiles == nil {
			http.NotFound(w, r)
			return
		}
		files = s.opts.LocalFiles
	case s.opts.HomeChannelID:
		if s.opts.HomeChannelID == 0 || s.opts.HomeFiles == nil {
			http.NotFound(w, r)
			return
		}
		files = s.opts.HomeFiles
	default:
		http.NotFound(w, r)
		return
	}
	file, err := files.Get(r.Context(), messageID)
	if errors.Is(err, catalog.ErrNotFound) && channel == s.opts.ChannelID && s.opts.Live != nil {
		file, err = s.opts.Live(r.Context(), messageID)
	}
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.log.Error("catalog lookup failed", "message", messageID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.ServeFile(w, r, file)
}

// ServeFile answers one GET or HEAD request for a file.
func (s *FileServer) ServeFile(w http.ResponseWriter, r *http.Request, file media.File) {
	if file.Backend != "" {
		s.serveStored(w, r, file)
		return
	}
	// Fetch the first block before sending headers, so a Telegram failure becomes a
	// clean 502 and not a truncated 200.
	if r.Method == http.MethodGet {
		if start, ok := rangeStart(r.Header.Get("Range"), file.Size); ok {
			if _, err := s.engine.Block(r.Context(), file, start/media.BlockSize); err != nil {
				if r.Context().Err() == nil {
					s.log.Error("cannot read from telegram", "message", file.MessageID, "err", err)
					http.Error(w, "cannot read from telegram", http.StatusBadGateway)
				}
				return
			}
		}
	}

	w.Header().Set("Content-Type", contentType(file))
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d"`, file.DocID, file.Size))
	reader := newReader(r.Context(), s.engine, file, s.opts.Readahead)
	mode := r.Header.Get(BackgroundHeader)
	paced := mode != "" && mode != ShortRead && s.opts.BackgroundBytesPerSecond > 0
	reader.background = paced || mode == ShortRead
	if paced {
		reader.pacer = newBackgroundPacer(s.opts.BackgroundBytesPerSecond, s.engine.busy)
	} else {
		reader.pacer = s.engine.limit(r, file)
	}
	http.ServeContent(w, r, "", file.Date, reader)
}

func contentType(file media.File) string {
	if strings.Contains(file.MIME, "/") {
		return file.MIME
	}
	return "application/octet-stream"
}

// rangeStart returns the first requested byte for the common single-range form.
func rangeStart(header string, size int64) (int64, bool) {
	if size <= 0 {
		return 0, false
	}
	if header == "" {
		return 0, true
	}
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return 0, false
	}
	first, _, ok := strings.Cut(spec, "-")
	if !ok || first == "" {
		return 0, false
	}
	start, err := strconv.ParseInt(first, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, false
	}
	return start, true
}
