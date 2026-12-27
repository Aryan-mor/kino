package localplay

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/media"
)

type rig struct {
	*testing.T
	*Service
	dir string
}

func newRig(t *testing.T) *rig {
	base := t.TempDir()
	cat, err := catalog.Open(filepath.Join(base, "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	dir := filepath.Join(base, "films")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := New(cat, []string{dir})
	s.EnvPath, s.Log = filepath.Join(base, ".env"), slog.New(slog.NewTextHandler(io.Discard, nil))
	return &rig{T: t, Service: s, dir: dir}
}

func (r *rig) write(rel, text string) {
	r.Helper()
	file := filepath.Join(r.dir, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		r.Fatal(err)
	}
}

// scan returns the library by path.
func (r *rig) scan() map[string]media.File {
	r.Helper()
	if err := r.Scan(r.Context()); err != nil {
		r.Fatal(err)
	}
	all, err := r.Cat.All(r.Context())
	if err != nil {
		r.Fatal(err)
	}
	out := map[string]media.File{}
	for _, f := range all {
		out[f.RelPath] = f
	}
	return out
}

func TestFilesAreFiledLikePosts(t *testing.T) {
	r := newRig(t)
	r.write("The Matrix (1999)/The.Matrix.1999.1080p.mkv", "a")
	r.write("The Matrix (1999)/copy/The.Matrix.1999.1080p.mkv", "bb")
	r.write("Some Show/Season 1/Some.Show.S01E02.mkv", "c")
	r.write("notes.txt", "d")
	var paths []string
	got := r.scan()
	for rel, f := range got {
		paths = append(paths, rel)
		if f.Backend != Name || f.ChannelID != 0 || f.DocID >= 0 || f.MessageID <= 0 {
			t.Errorf("%s: %+v", rel, f)
		}
	}
	slices.Sort(paths)
	if len(paths) != 3 || !strings.HasPrefix(paths[0], "Movies/The Matrix (1999)/") || !strings.HasPrefix(paths[1], "Movies/The Matrix (1999)/") ||
		paths[2] != "Shows/Some Show/Season 01/Some Show S01E02.strm" {
		t.Errorf("filed as %q", paths)
	}
}

func TestWhatHappensToAFile(t *testing.T) {
	r := newRig(t)
	const rel = "Movies/Arrival (2016)/Arrival (2016).strm"
	r.write("Arrival (2016).mkv", "one")
	first := r.scan()[rel]
	if err := r.Cat.MarkProbed(t.Context(), first.MessageID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if again := r.scan()[rel]; again.ProbedAt.IsZero() || again.Ref() != first.Ref() {
		t.Errorf("a second scan forgot what was measured: %+v", again)
	}

	r.write("Arrival (2016).mkv", "another one")
	replaced := r.scan()[rel]
	if replaced.Ref() != first.Ref() || replaced.DocID == first.DocID || !replaced.ProbedAt.IsZero() || replaced.Size != 11 {
		t.Errorf("a replaced file keeps its place and is measured again: %+v", replaced)
	}

	away := r.dir + "-away"
	if err := os.Rename(r.dir, away); err != nil {
		t.Fatal(err)
	}
	if len(r.scan()) != 1 {
		t.Error("an unplugged disk emptied the library")
	}
	// The place where a disk was mounted stays as an empty folder.
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if len(r.scan()) != 1 {
		t.Error("a disk that is not mounted emptied the library")
	}
	if err := errors.Join(os.Remove(r.dir), os.Rename(away, r.dir)); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		if err := os.Chmod(r.dir, 0); err != nil {
			t.Fatal(err)
		}
		if len(r.scan()) != 1 {
			t.Error("a folder that may not be read emptied the library")
		}
		if err := os.Chmod(r.dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(r.dir, "Arrival (2016).mkv"), filepath.Join(r.dir, "Dune (2021).mkv")); err != nil {
		t.Fatal(err)
	}
	if got := r.scan(); len(got) != 1 || got["Movies/Dune (2021)/Dune (2021).strm"].Size != 11 {
		t.Errorf("after a rename: %+v", got)
	}
}

func TestSubtitlesBesideAVideo(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{
		"Arrival (2016) 1080p.mkv", "Arrival (2016) 1080p.fa.srt", "arrival (2016) 1080p.EN.ass", "Arrival (2016) 1080p.srt",
		"Arrival (2016) 1080p.nfo", "Arrival (2016).srt", "Arrival (2016) 1080p.cut.fa.srt", "Arrival (2016) 1080p.cut.mkv", "Arrival (2016) 1080p.cut.mp4",
		"Arrival (2016) 1080p.txt.srt/inside", "other/Arrival (2016) 1080p.de.srt",
	} {
		r.write(name, name)
	}
	r.scan()
	all, err := r.Cat.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		files, err := r.Subtitles(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, one := range files {
			got = append(got, one.Name)
			if !strings.HasSuffix(string(one.Data), one.Name) {
				t.Errorf("%s holds %q", one.Name, one.Data)
			}
		}
		slices.Sort(got)
		want := ".EN.ass .fa.srt .srt"
		if strings.Contains(f.Key, ".cut.") {
			want = ".fa.srt"
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s has %q, want %q", f.Key, got, want)
		}
	}
	if files, err := r.Subtitles(t.Context(), media.File{MessageID: 1}); err != nil || files != nil {
		t.Errorf("a post in the channel has %v, %v", files, err)
	}
}

func TestChoosingFolders(t *testing.T) {
	r := newRig(t)
	r.write("Arrival (2016).mkv", "one")
	r.scan()
	mux := http.NewServeMux()
	(&Panel{r.Service}).Mount(mux, "/panel", func(h http.HandlerFunc) http.HandlerFunc { return h })
	ask := func(method, body, from string) (int, view) {
		q := httptest.NewRequest(method, "/panel/library-folders", strings.NewReader(body))
		q.RemoteAddr = from
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, q)
		var v view
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	const here = "127.0.0.1:5000"
	if code, v := ask("GET", "", here); code != http.StatusOK || len(v.Folders) != 1 || v.Folders[0].Files != 1 || v.Scanned == 0 {
		t.Errorf("%d %+v", code, v)
	}
	body := func(action, dir string) string {
		raw, _ := json.Marshal(map[string]string{action: dir})
		return string(raw)
	}
	other := t.TempDir()
	if code, _ := ask("POST", body("add", other), "192.168.1.5:5000"); code != http.StatusForbidden {
		t.Errorf("another computer chose a folder: %d", code)
	}
	for _, wrong := range []string{"{}", "x", body("add", filepath.Join(other, "nothing")), body("add", r.dir), body("remove", other)} {
		if code, _ := ask("POST", wrong, here); code != http.StatusBadRequest {
			t.Errorf("%s answered %d", wrong, code)
		}
	}
	if code, v := ask("POST", body("add", other), here); code != http.StatusOK || len(v.Folders) != 2 {
		t.Errorf("%d %+v", code, v)
	}
	if code, v := ask("POST", body("remove", r.dir), here); code != http.StatusOK || len(v.Folders) != 1 {
		t.Errorf("%d %+v", code, v)
	}
	if left := r.scan(); len(left) != 0 {
		t.Errorf("files of a removed folder stay: %+v", left)
	}
	if raw, err := os.ReadFile(r.EnvPath); err != nil || !strings.Contains(string(raw), EnvKey+"="+other) {
		t.Errorf("settings %q %v", raw, err)
	}
}
