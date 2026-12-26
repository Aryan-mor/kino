// Package localplay adds the videos in chosen folders of this computer to the library. They are
// played from where they are and nothing is uploaded, which is what internal/localmedia is for.
package localplay

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/localmedia"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/storage"
	"github.com/Aryan-mor/kino/internal/storage/local"
)

const (
	// Name is the backend of these files in media.File. It is part of their item ids.
	Name = "local"
	// EnvKey is the settings-file key that holds the folders, separated by a vertical bar.
	EnvKey = "LIBRARY_DIRS"

	scanEvery = 10 * time.Minute
)

// Service keeps the catalog of the local files in step with the folders.
type Service struct {
	// Cat holds only these files. Nothing that writes to a channel may read it.
	Cat     *catalog.Catalog
	Files   *local.Backend
	EnvPath string
	// Exclude lists folders that hold Kino's own files.
	Exclude []string
	// Events hears of new files. It may be nil.
	Events *events.Bus
	Log    *slog.Logger

	mu      sync.Mutex
	dirs    []string
	folders []localmedia.Folder
	scanned time.Time
	// scanning is held during a scan, so two never write at once.
	scanning sync.Mutex
	wake     chan struct{}
}

// New returns a Service for these folders.
func New(cat *catalog.Catalog, dirs []string) *Service {
	return &Service{Cat: cat, Files: local.New(dirs), dirs: dirs, wake: make(chan struct{}, 1)}
}

// Run scans the folders now and then until ctx ends.
func (s *Service) Run(ctx context.Context) {
	again := time.NewTicker(scanEvery)
	defer again.Stop()
	for {
		if err := s.Scan(ctx); err != nil && ctx.Err() == nil {
			s.Log.Warn("cannot read the local library", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-again.C:
		case <-s.wake:
		}
	}
}

// Scan brings the catalog up to date. The files of a folder that cannot be read right now stay, so
// an unplugged disk does not empty the library.
func (s *Service) Scan(ctx context.Context) error {
	s.scanning.Lock()
	defer s.scanning.Unlock()
	dirs := s.list()
	found, folders := localmedia.Scan(ctx, dirs, s.Exclude)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	all, err := s.Cat.All(ctx)
	if err != nil {
		return err
	}
	known := make(map[int]media.File, len(all))
	for _, f := range all {
		known[f.MessageID] = f
	}
	for _, one := range found {
		f := describe(one)
		old, had := known[f.MessageID]
		delete(known, f.MessageID)
		if had && old.DocID == f.DocID {
			continue
		}
		if err := s.put(ctx, f, !had); err != nil {
			return err
		}
	}
	away := outOfReach(folders)
	for _, f := range known {
		if away[folderOf(f.Key)] || !s.gone(ctx, f) {
			continue
		}
		if err := s.Cat.Delete(ctx, f.MessageID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.folders, s.scanned = folders, time.Now()
	s.mu.Unlock()
	return nil
}

// gone is false for a file that is only out of reach. The scan passes over a folder it may not read.
func (s *Service) gone(ctx context.Context, f media.File) bool {
	_, err := s.Files.Stat(ctx, f.Key)
	return err == nil || errors.Is(err, storage.ErrNotFound)
}

func (s *Service) put(ctx context.Context, f media.File, fresh bool) error {
	taken, err := s.Cat.PathTaken(ctx, f.RelPath, f.MessageID)
	if err != nil {
		return err
	}
	if taken {
		f.RelPath = relPath(f, "tg"+strconv.Itoa(f.MessageID))
	}
	if err := s.Cat.Put(ctx, f); err != nil {
		return err
	}
	if fresh {
		s.Events.Publish(events.Event{Name: events.FileAdded, File: f})
	}
	return nil
}

// describe turns a file on disk into an entry of the library, named as the indexer names a post.
func describe(one localmedia.File) media.File {
	f := media.File{
		MessageID: int(one.ID), Backend: Name, Key: local.Key(one.Root, one.Rel), Size: one.Size,
		FileName: one.UploadName, Caption: one.Caption, Date: one.ModTime,
	}
	f.DocID = contentID(f)
	if one.Kind == localmedia.KindOther {
		f.RelPath = path.Join("Home", naming.Sanitize(strings.TrimSuffix(one.Name, path.Ext(one.Name)))+" tg"+strconv.Itoa(f.MessageID)+".strm")
	} else {
		f.RelPath = relPath(f, "")
	}
	return f
}

func relPath(f media.File, suffix string) string {
	return naming.Parse(f.FileName, f.Caption).RelPath(f.MessageID, suffix)
}

// contentID changes when the file is replaced, so nothing measured on the old one is used for the
// new one. It is negative, and Telegram's own ids never are.
func contentID(f media.File) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(f.Key + "\n" + strconv.FormatInt(f.Size, 10) + "\n" + strconv.FormatInt(f.Date.UnixNano(), 10)))
	return -int64(h.Sum64()>>1) - 1
}

func folderOf(key string) string {
	id, _, _ := strings.Cut(key, "/")
	return id
}

// outOfReach returns the folders whose files may only be away. The place of a disk that is not mounted
// is an empty folder on Linux, and a disk can go away during the scan.
// shortcut: a folder that was really emptied keeps its entries until it is taken off the list.
func outOfReach(folders []localmedia.Folder) map[string]bool {
	out := map[string]bool{}
	for _, f := range folders {
		if inside, err := os.ReadDir(f.Path); err != nil || len(inside) == 0 {
			out[folderOf(local.Key(f.Path, ""))] = true
		}
	}
	return out
}

func (s *Service) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dirs
}

// AddFolder adds the videos of a folder to the library.
func (s *Service) AddFolder(raw string) error {
	next, err := localmedia.AddFolder(s.list(), raw, s.Exclude)
	if err != nil {
		return err
	}
	return s.use(next)
}

// RemoveFolder takes the videos of a folder out of the library. The files are not touched.
func (s *Service) RemoveFolder(raw string) error {
	next, err := localmedia.RemoveFolder(s.list(), raw)
	if err != nil {
		return err
	}
	return s.use(next)
}

func (s *Service) use(dirs []string) error {
	if err := setup.UpdateEnv(s.EnvPath, map[string]string{EnvKey: strings.Join(dirs, "|")}); err != nil {
		return err
	}
	s.mu.Lock()
	s.dirs = dirs
	s.mu.Unlock()
	s.Files.SetFolders(dirs)
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}
