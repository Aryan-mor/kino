package indexer

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/autofilter"
)

var india = autofilter.Title{Countries: []string{"IN"}, MadeFor: []string{}}

func TestAFileSentByHandPassesEveryFilter(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	env := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(env, []byte("INDEX_QUALITIES=1080\nAUTO_FILTER_EXCLUDE_COUNTRIES=IN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.idx.SetSettings(env)
	r.idx.SetCountryFilter(func(context.Context, int, bool) (autofilter.Title, error) { return india, nil }, env)
	r.src.video(1, "Heat.1995.480p.mkv", "tmdb 949")
	r.src.video(2, "Heat.1995.480p.mkv", "tmdb 949")
	if _, err := r.idx.Add(ctx, *r.src.msgs[2].File); err == nil {
		t.Error("an unwanted file was taken")
	}
	if err := r.cat.KeepDoc(ctx, 100); err != nil {
		t.Fatal(err)
	}
	got, err := r.idx.Add(ctx, *r.src.msgs[1].File)
	if err != nil {
		t.Fatal(err)
	}
	// A whole sync applies both filters to what is already there.
	for range 2 {
		if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
			t.Fatal(err)
		}
	}
	all, err := r.cat.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].MessageID != 1 || !all[0].Kept || !r.exists(got.RelPath) {
		t.Fatalf("library holds %+v", all)
	}
}

func TestTheCountryRuleSparesWhatWasAskedForAndWhatIsThere(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	env := filepath.Join(t.TempDir(), ".env")
	filter := func(line string) {
		t.Helper()
		if err := os.WriteFile(env, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	filter("")
	r.idx.KeepListed = true
	r.idx.SetCountryFilter(func(_ context.Context, id int, _ bool) (autofilter.Title, error) {
		if id == 4 {
			return autofilter.Title{}, errors.New("TMDB could not be reached")
		}
		return india, nil
	}, env)
	r.idx.SetRequested(func(_ context.Context, id int, _ bool) (bool, error) { return id == 3, nil })
	r.src.video(1, "One.2001.mkv", "tmdb 1")
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	filter("AUTO_FILTER_EXCLUDE_COUNTRIES=IN")
	r.src.video(2, "Two.2002.mkv", "tmdb 2")
	r.src.video(3, "Three.2003.mkv", "tmdb 3")
	r.src.video(4, "Four.2004.mkv", "tmdb 4")
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	all, err := r.cat.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, f := range all {
		ids = append(ids, f.MessageID)
	}
	if !slices.Equal(ids, []int{1, 3, 4}) {
		t.Errorf("library holds %v", ids)
	}
}

func TestAddMovesAFileToItsNewTitle(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.src.video(1, "a.mkv", "Heat (1995)\nhttps://www.themoviedb.org/movie/949")
	old, err := r.idx.Add(ctx, *r.src.msgs[1].File)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.cat.MarkProbed(ctx, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := r.cat.SetSubtitleOutcome(ctx, 1, "found"); err != nil {
		t.Fatal(err)
	}
	r.src.video(1, "a.mkv", "The Matrix (1999)\nhttps://www.themoviedb.org/movie/603")
	next, err := r.idx.Add(ctx, *r.src.msgs[1].File)
	if err != nil {
		t.Fatal(err)
	}
	if r.exists(old.RelPath) || !r.exists(next.RelPath) {
		t.Errorf("old %q still there or new %q missing", old.RelPath, next.RelPath)
	}
	f, err := r.cat.Get(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !f.ProbedAt.IsZero() || f.SubtitleOutcome != "" {
		t.Errorf("what was learned about the old title stayed: %+v", f)
	}
}

// Without an external Jellyfin nothing reads .strm files. The folder of a film still holds what
// Identify wrote about it, so it has to stay as long as one version of the film does.
func TestALibraryWithoutStrmFilesKeepsTheFoldersInUse(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.idx.lib.WithoutStrm(func(dir, except string) (bool, error) { return r.cat.FolderUsed(ctx, dir, except) })
	r.idx.SetIdentifier(fakeIdent{"Family Trip": 77})
	r.src.video(1, "Family.Trip.720p.mkv", "")
	r.src.video(2, "Family.Trip.1080p.mkv", "")
	r.src.video(3, "Lost.S01E02.mkv", "")
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	if err := r.idx.Rewrite(ctx); err != nil {
		t.Fatal(err)
	}
	all, err := r.cat.All(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("library holds %+v, %v", all, err)
	}
	for _, f := range all {
		if r.exists(f.RelPath) {
			t.Errorf("%s was written", f.RelPath)
		}
	}
	const nfo = "Movies/Family Trip/movie.nfo"
	if err := r.idx.remove(ctx, all[0]); err != nil {
		t.Fatal(err)
	}
	if !r.exists(nfo) {
		t.Fatal("the other version lost its TMDB id")
	}
	// The film gets a year, which moves it to another folder.
	r.src.video(2, "Family.Trip.1999.1080p.mkv", "")
	if _, err := r.idx.Add(ctx, *r.src.msgs[2].File); err != nil {
		t.Fatal(err)
	}
	if r.exists(nfo) {
		t.Error("the folder of a title without files stayed")
	}
}

func TestExcludedTitlesAreListedAndRemovedOnRequest(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	env := filepath.Join(t.TempDir(), ".env")
	r.src.video(1, "One.2001.mkv", "tmdb 1")
	r.src.video(2, "One.2001.1080p.mkv", "tmdb 1")
	r.src.video(3, "Liked.2003.mkv", "tmdb 3")
	r.src.video(4, "Unknown.2004.mkv", "tmdb 4")
	r.src.video(5, "Original.2005.mkv", "tmdb 5")
	r.src.video(6, "Show.S01E01.mkv", "tmdb 1")
	r.src.video(7, "Second.2007.mkv", "tmdb 7")
	r.idx.KeepListed = true
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	line := "AUTO_FILTER_EXCLUDE_COUNTRIES=IN\nAUTO_FILTER_COUNTRY_EXCEPT_NETWORKS=netflix\n"
	if err := os.WriteFile(env, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	r.idx.SetCountryFilter(func(_ context.Context, id int, series bool) (autofilter.Title, error) {
		switch {
		case id == 4:
			return autofilter.Title{}, errors.New("TMDB could not be reached")
		case id == 5:
			return autofilter.Title{Countries: []string{"IN"}, MadeFor: []string{"netflix"}}, nil
		case id == 7:
			return autofilter.Title{Countries: []string{"IN", "US"}}, nil
		case series:
			return autofilter.Title{Countries: []string{"US"}}, nil
		}
		return india, nil
	}, env)
	liked := map[int]bool{3: true}
	r.idx.SetRequested(func(_ context.Context, id int, _ bool) (bool, error) { return liked[id], nil })

	titles, unchecked, err := r.idx.Excluded(ctx)
	if err != nil || unchecked != 1 || len(titles) != 2 {
		t.Fatalf("listed %+v, unchecked %d, %v", titles, unchecked, err)
	}
	if first := titles[0]; first.TitleRef != (TitleRef{TMDB: 1}) || first.Name != "One" || len(first.Files) != 2 || first.Partner {
		t.Errorf("first title is %+v", first)
	}
	if !titles[1].Partner {
		t.Error("a film India made with an allowed country is not marked")
	}

	liked[7] = true // marked after the list was shown
	picked := []TitleRef{{TMDB: 1}, {TMDB: 1, Series: true}, {TMDB: 3}, {TMDB: 5}, {TMDB: 7}}
	if removed, err := r.idx.RemoveExcluded(ctx, picked); err != nil || removed != 1 {
		t.Fatalf("removed %d, %v", removed, err)
	}
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	all, err := r.cat.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, f := range all {
		ids = append(ids, f.MessageID)
	}
	if !slices.Equal(ids, []int{3, 4, 5, 6, 7}) {
		t.Errorf("library holds %v", ids)
	}
}

func TestAPickedFileJoinsTheFilmThatIsThere(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.src.video(1, "Heat.1995.480p.mkv", "")
	r.src.video(2, "Heat.Remastered.1996.1080p.mkv", "")
	old, err := r.idx.Add(ctx, *r.src.msgs[1].File)
	if err != nil {
		t.Fatal(err)
	}
	folder := path.Base(path.Dir(old.RelPath))
	if err := r.cat.PickDoc(ctx, r.src.msgs[2].File.DocID, 949, folder); err != nil {
		t.Fatal(err)
	}
	got, err := r.idx.Add(ctx, *r.src.msgs[2].File)
	if err != nil {
		t.Fatal(err)
	}
	if path.Dir(got.RelPath) != path.Dir(old.RelPath) || got.RelPath == old.RelPath || !r.exists(got.RelPath) {
		t.Fatalf("%q is not beside %q", got.RelPath, old.RelPath)
	}
	held, err := r.cat.HoldsFile(ctx, got.DocID, "", 0)
	if err != nil || !held {
		t.Fatalf("held %v, %v", held, err)
	}
}

func TestAPickedFileWithAnUnclearNameStays(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.src.video(1, "clip.mkv", "")
	doc := r.src.msgs[1].File.DocID
	// It was published and removed before, which must not make it a duplicate now.
	if err := r.cat.SetInbox(ctx, 9, "ready", 8, doc); err != nil {
		t.Fatal(err)
	}
	if err := r.cat.PickDoc(ctx, doc, 949, ""); err != nil {
		t.Fatal(err)
	}
	if known, err := r.cat.DocPublished(ctx, doc); err != nil || known {
		t.Fatalf("still published: %v, %v", known, err)
	}
	got, err := r.idx.Add(ctx, *r.src.msgs[1].File)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.idx.Identify(ctx); err != nil {
		t.Fatal(err)
	}
	// An edited caption is read again, and must not drop it either.
	r.src.video(1, "clip.mkv", "better sound")
	if _, err := r.idx.Sync(ctx, FullWindow); err != nil {
		t.Fatal(err)
	}
	if !r.exists(got.RelPath) {
		t.Fatal("the picked file was removed")
	}
}
