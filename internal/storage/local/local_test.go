package local

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/storage"
)

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func read(b *Backend, key string) (string, error) {
	body, err := b.Open(context.Background(), key, 0, 100)
	if err != nil {
		return "", err
	}
	defer body.Close()
	raw, err := io.ReadAll(body)
	return string(raw), err
}

func TestReadingParts(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a", "film.mkv"), "0123456789")
	b, key := New([]string{dir}), Key(dir, filepath.Join("a", "film.mkv"))
	info, err := b.Stat(t.Context(), key)
	if err != nil || info.Size != 10 || info.ModTime.IsZero() {
		t.Fatalf("%+v %v", info, err)
	}

	r := storage.NewReader(t.Context(), b, key, info.Size)
	defer r.Close()
	part := make([]byte, 4)
	for _, tc := range []struct {
		at   int64
		want string
		err  error
	}{{0, "0123", nil}, {6, "6789", nil}, {8, "89", io.EOF}, {10, "", io.EOF}, {99, "", io.EOF}} {
		n, err := r.ReadAt(part, tc.at)
		if string(part[:n]) != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("at %d: %q %v", tc.at, part[:n], err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.ServeContent(w, q, "film.mkv", time.Time{}, storage.NewReader(q.Context(), b, key, info.Size))
	}))
	defer srv.Close()
	for header, want := range map[string]string{"": "0123456789", "bytes=2-4": "234", "bytes=-3": "789", "bytes=7-": "789"} {
		q, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
		q.Header.Set("Range", header)
		res, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if string(got) != want || err != nil {
			t.Errorf("%q: %q %v", header, got, err)
		}
	}
}

func TestNothingOutsideTheFoldersIsRead(t *testing.T) {
	base := t.TempDir()
	dir, secret := filepath.Join(base, "films"), filepath.Join(base, "private", "secret.txt")
	write(t, filepath.Join(dir, "film.mkv"), "film")
	write(t, secret, "secret")
	b := New([]string{dir})

	keys := []string{Key(dir, "../private/secret.txt"), Key(filepath.Dir(secret), "secret.txt"), Key(dir, ""), Key(dir, filepath.ToSlash(secret)), "", "/", "nonsense"}
	if err := os.Symlink(secret, filepath.Join(dir, "link.mkv")); err == nil {
		keys = append(keys, Key(dir, "link.mkv"))
	} else {
		t.Log("symbolic links cannot be made here:", err)
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "junction"), filepath.Dir(secret)).CombinedOutput(); err != nil {
			t.Fatalf("cannot make a junction: %v %s", err, out)
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "junction", "secret.txt")); err != nil || string(raw) != "secret" {
			t.Fatalf("the junction leads nowhere: %v", err)
		}
		keys = append(keys, Key(dir, "junction/secret.txt"))
	}
	for _, key := range keys {
		if got, err := read(b, key); err == nil {
			t.Errorf("%s gave %q", key, got)
		}
	}
	if got, err := read(b, Key(dir, "film.mkv")); got != "film" || err != nil {
		t.Errorf("the film itself: %q %v", got, err)
	}
}

func TestAFileThatIsGone(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "film.mkv")
	write(t, file, "film")
	b := New([]string{dir})
	if err := os.Rename(file, filepath.Join(dir, "other.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Stat(t.Context(), Key(dir, "film.mkv")); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a renamed file: %v", err)
	}
	key := Key(dir, "other.mkv")
	b.SetFolders(nil)
	if _, err := b.Stat(t.Context(), key); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a folder that was removed: %v", err)
	}
	// An open file must not keep its folder from being renamed or unplugged.
	b.SetFolders([]string{dir})
	if _, err := b.Stat(t.Context(), key); err != nil {
		t.Error(err)
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Error(err)
	}
	if _, err := b.Stat(t.Context(), key); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a folder that is away: %v", err)
	}
	_ = os.Rename(dir+"-moved", dir)
}
