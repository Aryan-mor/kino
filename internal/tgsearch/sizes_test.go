package tgsearch

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/tguser"
)

func only1080AndUp(t *testing.T) func() indexqual.Set {
	t.Helper()
	set, err := indexqual.Parse("1080,2k,4k")
	if err != nil {
		t.Fatal(err)
	}
	set.SkipCAM = true
	return func() indexqual.Set { return set }
}

func episodeHit(id int, name string, width, height int) tguser.SearchHit {
	return tguser.SearchHit{
		ChannelID: 42, MessageID: id, DocID: int64(id), Name: name, Width: width, Height: height, Video: true, Size: 30,
	}
}

// outcomeOfPass runs one pass and returns how the search of its title ended.
func outcomeOfPass(s *Service) Outcome {
	var last Outcome
	s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
	s.pass(context.Background())
	return last
}

func TestOnlySizesTheLibraryKeepsAreCopied(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{channel: []tguser.SearchHit{
		episodeHit(1, "Breaking.Bad.2008.S01E01.720p.mkv", 0, 0),
		episodeHit(2, "Breaking.Bad.2008.S01E01.1080p.mkv", 0, 0),
		episodeHit(3, "Breaking.Bad.2008.S01E02.mkv", 1280, 720),
		episodeHit(4, "Breaking.Bad.2008.S01E03.mkv", 0, 0),
		episodeHit(5, "Breaking.Bad.2008.S01E04.1080p.HDCAM.mkv", 0, 0),
	}}}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := seriesService(tg, &now)
	s.Sizes = only1080AndUp(t)

	s.pass(context.Background())

	// The file that says no size at all is measured by the library.
	if !slices.Equal(tg.got, []int{2, 4}) {
		t.Fatalf("copied %v", tg.got)
	}
}

func TestASearchSaysThatOnlyALeftOutSizeWasFound(t *testing.T) {
	low := episodeHit(1, "Breaking.Bad.2008.S01E01.720p.mkv", 0, 0)
	tagged := low
	tagged.Caption = "#tm_tv_1396_1_1"
	for name, tg := range map[string]*seriesTG{
		"direct channel": {chainTG: chainTG{channel: []tguser.SearchHit{low}}},
		"hashtag":        {chainTG: chainTG{fakeTG: fakeTG{hits: []tguser.SearchHit{tagged}}}},
	} {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		s := seriesService(tg, &now)
		s.Sizes = only1080AndUp(t)
		if got := outcomeOfPass(s); got != LeftOut || tg.got != nil {
			t.Errorf("%s: outcome %v, copied %v", name, got, tg.got)
		}
	}
}

// The library dropped these files before the search looked at sizes itself.
func TestTheSizeIsTheReasonForAFileDroppedBefore(t *testing.T) {
	cat := openCat(t)
	if err := cat.SetInbox(context.Background(), 9, "skipped", 0, 1); err != nil {
		t.Fatal(err)
	}
	tg := &seriesTG{chainTG: chainTG{channel: []tguser.SearchHit{episodeHit(1, "Breaking.Bad.2008.S01E01.720p.mkv", 0, 0)}}}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := seriesService(tg, &now)
	s.Store, s.Sizes = cat, only1080AndUp(t)

	if got := outcomeOfPass(s); got != LeftOut || tg.got != nil {
		t.Fatalf("outcome %v, copied %v", got, tg.got)
	}
}

func TestACopyOnItsWayIsNotHiddenByALeftOutFile(t *testing.T) {
	cat := openCat(t)
	if err := cat.MarkSeenTag(context.Background(), "#tm_tv_1396_1_1", catalog.SeenDone); err != nil {
		t.Fatal(err)
	}
	low := episodeHit(1, "Breaking.Bad.2008.S01E01.720p.mkv", 0, 0)
	low.Caption = "#tm_tv_1396_1_1"
	tg := &seriesTG{chainTG: chainTG{channel: []tguser.SearchHit{low}, fakeTG: fakeTG{hits: []tguser.SearchHit{low}}}}
	now := time.Now()
	s := seriesService(tg, &now)
	s.Store, s.Sizes = cat, only1080AndUp(t)

	if got := outcomeOfPass(s); got != Have || tg.got != nil {
		t.Fatalf("outcome %v, copied %v", got, tg.got)
	}
}

func TestASeriesIsReadPastTheFirstPage(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{channel: episodes(150)}}
	q := show()
	q.Had = map[Episode]bool{}
	for i := 1; i <= 100; i++ {
		q.Had[Episode{Season: 1, Number: i}] = true
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := seriesService(tg, &now)
	s.Want = listWant{q}

	s.pass(context.Background())

	if !slices.Equal(tg.got, []int{101, 102, 103}) {
		t.Fatalf("copied %v", tg.got)
	}
}

func TestABotFileOfALeftOutSizeIsNotForwarded(t *testing.T) {
	tg := &chainTG{posts: []tguser.TextPost{{
		ChannelID: 7, MessageID: 3, Text: "Spider-Man: Brand New Day 2026", Links: []string{"https://t.me/bot?start=x"},
	}}}
	news := &fakeNews{posts: []tguser.Post{{
		ID: 1, DocID: 1, Name: "Spider-Man.Brand.New.Day.2026.mkv", Width: 1280, Height: 720, Size: 30,
	}}}
	q := film()
	q.Request = true
	s := &Service{
		TG: tg, Want: listWant{q}, News: news, Sizes: only1080AndUp(t),
		Lists: memLists{news: []catalog.Source{{ID: 2, ChannelID: 7, Enabled: true}}},
		Sleep: func(context.Context, time.Duration) error { return nil },
	}

	got := outcomeOfPass(s)

	// Every search text finds the post. Its link is opened once, and stays unrecorded.
	if got != LeftOut || len(news.opened) != 1 || news.finished != nil {
		t.Fatalf("outcome %v, opened %v, forwarded %v", got, news.opened, news.finished)
	}
}
