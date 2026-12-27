package tgsearch

import (
	"context"
	"testing"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/tguser"
)

func TestARefusedCopyMovesOnToAnotherFile(t *testing.T) {
	ctx := context.Background()
	cat := openCat(t)
	hit := func(id int, doc int64) tguser.SearchHit {
		return tguser.SearchHit{ChannelID: 4, MessageID: id, DocID: doc, Caption: "#tm_m_603", Video: true, Size: 30}
	}
	tg := &recTG{hits: []tguser.SearchHit{hit(15, 100)}}
	var last Outcome
	s := &Service{
		TG: tg, Store: cat, Want: listWant{{TMDB: 603, Movie: true, Request: true}}, Refusals: make(chan int64, 1),
		Report: func(_ context.Context, _ Query, o Outcome) { last = o },
	}
	s.pass(ctx)
	if len(tg.copied) != 1 || last != Copied {
		t.Fatalf("copied %v, outcome %v", tg.copied, last)
	}
	// The library turns the file down.
	if err := cat.SetInbox(ctx, 50, "rejected", 0, 100); err != nil {
		t.Fatal(err)
	}
	s.FileRefused(ctx, 999) // nothing a search copied
	s.FileRefused(ctx, 100)
	s.dropCopy(ctx, <-s.Refusals, map[string]bool{})

	s.pass(ctx)
	if len(tg.copied) != 1 || last != Unusable {
		t.Fatalf("the refused file again: copied %v, outcome %v", tg.copied, last)
	}
	s.forgetSearch(ctx, Query{TMDB: 603, Movie: true})
	tg.hits = append(tg.hits, hit(16, 200))
	s.pass(ctx)
	if len(tg.copied) != 2 || tg.copied[1] != 16 || last != Copied {
		t.Fatalf("copied %v, outcome %v", tg.copied, last)
	}
}

func TestAFilmWhoseFilesKeepBeingRefusedIsGivenUp(t *testing.T) {
	ctx := context.Background()
	cat := openCat(t)
	tg := &recTG{}
	for i := range 6 {
		tg.hits = append(tg.hits, tguser.SearchHit{ChannelID: 4, MessageID: i + 1, DocID: int64(i + 100), Caption: "#tm_m_603", Video: true, Size: 30})
	}
	var last Outcome
	q := Query{TMDB: 603, Movie: true, Request: true}
	s := &Service{
		TG: tg, Store: cat, Want: listWant{q},
		Report: func(_ context.Context, _ Query, o Outcome) { last = o },
	}
	for range 6 {
		s.pass(ctx)
		if len(tg.copied) == 0 {
			t.Fatal("nothing copied")
		}
		doc := int64(tg.copied[len(tg.copied)-1] + 99)
		if err := cat.SetInbox(ctx, int(doc), "skipped", 0, doc); err != nil {
			t.Fatal(err)
		}
		s.dropCopy(ctx, doc, map[string]bool{})
	}
	if len(tg.copied) != 3 || last != Unusable {
		t.Fatalf("copied %v, outcome %v", tg.copied, last)
	}
	// Asking again starts the count anew.
	s.forgetSearch(ctx, q)
	s.pass(ctx)
	if len(tg.copied) != 4 {
		t.Fatalf("copied after asking again %v", tg.copied)
	}
}

func TestACopyOfSeveralFilesWaitsForTheLastOne(t *testing.T) {
	ctx := context.Background()
	cat := openCat(t)
	s := &Service{Store: cat}
	q := Query{TMDB: 603, Movie: true}
	s.markSeen(ctx, q.Text(), catalog.SeenDone)
	s.noteCopy(ctx, q, q.Text(), 100, 200)
	if err := cat.SetInbox(ctx, 1, "skipped", 0, 100); err != nil {
		t.Fatal(err)
	}
	if err := cat.SetInbox(ctx, 2, "open", 0, 200); err != nil {
		t.Fatal(err)
	}
	s.dropCopy(ctx, 100, map[string]bool{})
	if st, _ := s.seenState(ctx, q.Text()); st != catalog.SeenDone {
		t.Fatal("forgotten while a file of the same copy waits")
	}
	if err := cat.SetInbox(ctx, 2, "rejected", 0, 200); err != nil {
		t.Fatal(err)
	}
	s.dropCopy(ctx, 200, map[string]bool{})
	if st, _ := s.seenState(ctx, q.Text()); st != "" {
		t.Fatalf("still %q after every file was refused", st)
	}
	s.dropCopy(ctx, 100, map[string]bool{})
	if _, n := s.seenState(ctx, refusedKey(q.Text())); n != 1 {
		t.Fatalf("one copy counted %d times", n)
	}
}

type duringCopyTG struct {
	recTG
	during func()
}

func (d *duringCopyTG) Copy(ctx context.Context, ref tguser.SourceRef, ids []int) error {
	d.during()
	return d.recTG.Copy(ctx, ref, ids)
}

func TestARefusalThatArrivesDuringTheCopyIsKept(t *testing.T) {
	ctx := context.Background()
	cat := openCat(t)
	tg := &duringCopyTG{recTG: recTG{hits: []tguser.SearchHit{{ChannelID: 4, MessageID: 15, DocID: 100, Caption: "#tm_m_603", Video: true, Size: 30}}}}
	s := &Service{TG: tg, Store: cat, Want: listWant{{TMDB: 603, Movie: true}}, Refusals: make(chan int64, 1)}
	tg.during = func() { s.FileRefused(ctx, 100) }
	s.pass(ctx)
	if len(s.Refusals) != 1 {
		t.Fatal("the refusal was dropped")
	}
}
