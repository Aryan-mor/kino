package tgsearch

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// inChannel answers like a channel that holds the film already.
type inChannel struct{ recTG }

func (*inChannel) InReady(context.Context, string) (bool, error) { return true, nil }

type fakeShelf struct {
	held []int64
	kept []int64
}

func (f *fakeShelf) HoldsFile(_ context.Context, docID int64, _ string, _ int64) (bool, error) {
	return slices.Contains(f.held, docID), nil
}

func (f *fakeShelf) Keep(_ context.Context, _ int, docID int64) error {
	f.kept = append(f.kept, docID)
	return nil
}

func matrixHit(message int, doc int64, name string) tguser.SearchHit {
	return tguser.SearchHit{ChannelID: 4, MessageID: message, DocID: doc, Name: name, Caption: "#tm_m_603", Video: true, Size: 30}
}

func TestAnotherFileIsOneTheLibraryNeverHad(t *testing.T) {
	ctx := context.Background()
	cat := openCat(t)
	q := Query{TMDB: 603, Movie: true, Request: true, Another: true, Held: []FileID{{Doc: 100}}}
	tg := &inChannel{recTG{hits: []tguser.SearchHit{
		matrixHit(1, 100, "Matrix.first.mkv"),
		matrixHit(2, 101, "Matrix.1999.1080p.HC.WEBRip.mkv"),
		matrixHit(3, 102, "Matrix.1999.CAM.mkv"),
		matrixHit(4, 103, "Matrix.on.the.shelf.mkv"),
	}}}
	shelf := &fakeShelf{held: []int64{103}}
	var last Outcome
	s := &Service{
		TG: tg, Store: cat, Shelf: shelf, Want: listWant{q}, Limits: Limits{QueryCooldown: -1},
		Report: func(_ context.Context, _ Query, o Outcome) { last = o },
	}
	s.pass(ctx)
	if len(tg.copied) != 0 || last != Missing {
		t.Fatalf("only bad and held files: copied %v, outcome %v", tg.copied, last)
	}

	tg.hits = append(tg.hits, matrixHit(5, 104, "Matrix.1999.1080p.WEB-DL.mkv"), matrixHit(6, 105, "Matrix.1999.720p.mkv"))
	s.pass(ctx)
	s.pass(ctx)

	// One file is on its way, so the second pass takes no other.
	if !slices.Equal(tg.copied, []int{5}) || !slices.Equal(shelf.kept, []int64{104}) || last != Have {
		t.Fatalf("copied %v, kept %v, outcome %v", tg.copied, shelf.kept, last)
	}

	// A request just made is searched a second time, which must not take a second file.
	s.forgetSearch(ctx, q)
	s.pass(ctx)
	if len(tg.copied) != 1 {
		t.Fatalf("searched twice: copied %v", tg.copied)
	}

	// The library turns it down, and the search goes on with the next one.
	if err := cat.SetInbox(ctx, 50, "rejected", 0, 104); err != nil {
		t.Fatal(err)
	}
	s.dropCopy(ctx, 104, map[string]bool{})
	s.pass(ctx)
	if !slices.Equal(tg.copied, []int{5, 6}) {
		t.Fatalf("after a refusal: copied %v", tg.copied)
	}

	// The second one arrived and is bad too. Wishing for another takes the next, without a wait.
	q.Held = append(q.Held, FileID{Doc: 105})
	s.Want = listWant{q}
	tg.hits = append(tg.hits, matrixHit(7, 106, "Matrix.1999.2160p.mkv"))
	s.pass(ctx)
	if !slices.Equal(tg.copied, []int{5, 6, 7}) {
		t.Fatalf("wished again: copied %v", tg.copied)
	}
}

func TestAnotherFileIsTakenFromNewsThoughTheChannelHoldsTheFilm(t *testing.T) {
	q := film()
	q.Another, q.Held = true, []FileID{{Name: "Spider-Man.Brand.New.Day.2026.HDRip.mkv", Size: 700 << 20}}
	tg := &chainTG{posts: []tguser.TextPost{{
		ChannelID: 77, MessageID: 3, Text: "Spider-Man: Brand New Day (2026)", Links: []string{"https://t.me/getbot?start=abc"},
	}}}
	post := func(doc int64, name string, size int64) tguser.Post {
		return tguser.Post{ID: int(doc), DocID: doc, Name: name, Size: size, Duration: 8000 * time.Second}
	}
	news := &fakeNews{posts: []tguser.Post{
		post(1, "Spider-Man.Brand.New.Day.2026.HDRip.mkv", 700<<20),
		post(2, "Spider-Man.Brand.New.Day.2026.1080p.mkv", 900<<20),
		post(3, "Spider-Man.Brand.New.Day.2026.720p.mkv", 800<<20),
	}}
	shelf := &fakeShelf{}
	cat := openCat(t)
	s := &Service{
		TG: tg, Store: cat, Shelf: shelf, Want: listWant{q}, News: news,
		Lists:  memLists{news: []catalog.Source{{ID: 2, ChannelID: 77, Enabled: true}}},
		Limits: Limits{QueryCooldown: -1}, Sleep: func(context.Context, time.Duration) error { return nil },
	}
	s.markSeen(context.Background(), q.Text(), catalog.SeenDone)

	s.pass(context.Background())

	if !slices.Equal(news.finished, []int{1}) || !slices.Equal(shelf.kept, []int64{2}) {
		t.Fatalf("finished %v, kept %v", news.finished, shelf.kept)
	}
}
