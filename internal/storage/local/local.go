// Package local makes chosen folders of this computer a storage backend. Nothing outside them can be
// read, also not through a link inside.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/Aryan-mor/kino/internal/storage"
)

// Backend reads the files below its folders.
type Backend struct {
	mu   sync.RWMutex
	dirs map[string]string
}

// New returns a Backend for these folders.
func New(dirs []string) *Backend {
	b := &Backend{}
	b.SetFolders(dirs)
	return b
}

// SetFolders replaces the folders.
func (b *Backend) SetFolders(dirs []string) {
	byID := make(map[string]string, len(dirs))
	for _, dir := range dirs {
		byID[folderID(dir)] = dir
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dirs = byID
}

// Key names a file by its folder and its path inside. The folder is a hash, so a key gives no hint
// about this computer.
func Key(dir, rel string) string { return folderID(dir) + "/" + filepath.ToSlash(rel) }

func folderID(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	sum := sha256.Sum256([]byte(filepath.ToSlash(dir)))
	return hex.EncodeToString(sum[:8])
}

// Stat implements storage.Backend.
func (b *Backend) Stat(_ context.Context, key string) (storage.Info, error) {
	f, info, err := b.open(key)
	if err != nil {
		return storage.Info{}, err
	}
	return storage.Info{Size: info.Size(), ModTime: info.ModTime()}, f.Close()
}

// Open implements storage.Backend.
func (b *Backend) Open(_ context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	f, _, err := b.open(key)
	if err != nil {
		return nil, err
	}
	return section{io.NewSectionReader(f, offset, length), f}, nil
}

// Beside returns the names of the files in the folder of a file, with that file among them.
func (b *Backend) Beside(key string) ([]string, error) {
	root, rel, err := b.root(key)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(filepath.Dir(filepath.FromSlash(rel)))
	if err != nil {
		return nil, notFound(err)
	}
	defer dir.Close()
	return dir.Readdirnames(-1)
}

type section struct {
	io.Reader
	io.Closer
}

// root opens the folder for each file, because an open folder cannot be renamed or unplugged on Windows.
func (b *Backend) root(key string) (root *os.Root, rel string, err error) {
	id, rel, _ := strings.Cut(key, "/")
	b.mu.RLock()
	dir, ok := b.dirs[id]
	b.mu.RUnlock()
	if !ok {
		return nil, "", storage.ErrNotFound
	}
	if root, err = os.OpenRoot(dir); err != nil {
		return nil, "", notFound(err)
	}
	return root, rel, nil
}

func (b *Backend) open(key string) (*os.File, os.FileInfo, error) {
	root, rel, err := b.root(key)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, nil, notFound(err)
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = storage.ErrNotFound
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

func notFound(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", storage.ErrNotFound, err)
	}
	return err
}
