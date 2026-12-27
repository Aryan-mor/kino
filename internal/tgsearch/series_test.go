package tgsearch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/tgerr"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/tguser"
)

type seriesTG struct {
	chainTG
	copyErr, readyErr error
	broken            int64 // a channel that cannot be searched
	bad               int   // a post that cannot be copied
	badTries          int
}

// SearchChannel honours limit, like Telegram.
func (f *seriesTG) SearchChannel(_ context.Context, ref tguser.SourceRef, _ string, limit int) ([]tguser.SearchHit, error) {
	if ref.ChannelID == f.broken {
		return nil, errors.New("CHANNEL_PRIVATE")
	}
	return f.channel[:min(limit, len(f.channel))], nil
}

func (f *seriesTG) InReady(ctx context.Context, tag string) (bool, error) {
	if f.readyErr != nil {
		return false, f.readyErr
	}
	return f.chainTG.InReady(ctx, tag)
}

func (f *seriesTG) Copy(ctx context.Context, ref tguser.SourceRef, ids []int) error {
	if f.copyErr != nil {
		return f.copyErr
	}
	if ids[0] == f.bad {
		f.badTries++
		return errors.New("MESSAGE_ID_INVALID")
	}
	return f.chainTG.Copy(ctx, ref, ids)
}

func show() Query {
	return Query{TMDB: 1396, Year: 2008, Title: "Breaking Bad", Request: true}
}

func episodes(n int) []tguser.SearchHit {
	var out []tguser.SearchHit
	for i := 1; i <= n; i++ {
		out = append(out, tguser.SearchHit{
			ChannelID: 42, MessageID: i, Name: fmt.Sprintf("Breaking.Bad.2008.S01E%02d.mkv", i), Video: true, Size: 30,
		})
	}
	return out
}

func seriesService(tg *seriesTG, now *time.Time) *Service {
	return &Service{
		TG: tg, Want: listWant{show()},
		Lists: memLists{sources: []catalog.Source{{ID: 1, ChannelID: 42, Enabled: true}}},
		Now:   func() time.Time { return *now },
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
}

func TestPassesFillALongSeriesFromADirectChannel(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{channel: episodes(50)}}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := seriesService(tg, &now)
	for range 20 {
		s.pass(context.Background())
		now = now.Add(15 * time.Minute)
	}
	got := map[int]bool{}
	for _, id := range tg.got {
		got[id] = true
	}
	if len(tg.got) != 50 || len(got) != 50 {
		t.Fatalf("copied %d files, %d episodes", len(tg.got), len(got))
	}
	// The pass that found nothing new put the series back on the slow schedule.
	if !s.coolingDown(context.Background(), show()) {
		t.Fatal("a series with nothing new is still due")
	}
}

func TestHeldEpisodesLeaveTheHashtagStepItsTurn(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{
		fakeTG: fakeTG{hits: []tguser.SearchHit{
			{ChannelID: 4, MessageID: 91, Caption: "#tm_tv_1396_1_1_en", Video: true, Size: 30},
			{ChannelID: 4, MessageID: 92, Caption: "#tm_tv_1396_1_2", Video: true, Size: 30},
		}},
		channel: episodes(1),
	}}
	now := time.Now()
	s := seriesService(tg, &now)
	var last Outcome
	s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
	s.pass(context.Background())
	now = now.Add(15 * time.Minute)
	s.pass(context.Background())
	if fmt.Sprint(tg.got) != "[1 92]" {
		t.Fatalf("copied %v", tg.got)
	}
	// Everything found is held, so the request is not reported as missing.
	now = now.Add(7 * time.Hour)
	s.pass(context.Background())
	if last != Have || len(tg.got) != 2 {
		t.Fatalf("outcome %v, copied %v", last, tg.got)
	}
}

// The next pass must not call a request missing while its file is on the way to the library.
func TestAHashtagCopyOnItsWayIsNotReportedMissing(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{fakeTG: fakeTG{hits: []tguser.SearchHit{
		{ChannelID: 4, MessageID: 91, Caption: "#tm_tv_1396_1_1_en", Video: true, Size: 30},
	}}}}
	now := time.Now()
	s := seriesService(tg, &now)
	var last Outcome
	s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
	s.pass(context.Background())
	s.pass(context.Background())
	if last != Have || len(tg.got) != 1 {
		t.Fatalf("outcome %v, copied %v", last, tg.got)
	}
}

func TestAFloodWaitBacksOffWithoutUsingATry(t *testing.T) {
	flood := tgerr.New(420, "FLOOD_WAIT_120")
	for name, tg := range map[string]*seriesTG{
		"copy":  {chainTG: chainTG{channel: episodes(1)}, copyErr: flood},
		"ready": {chainTG: chainTG{channel: episodes(1)}, readyErr: flood},
	} {
		now := time.Now()
		s := seriesService(tg, &now)
		s.pass(context.Background())
		if _, tries := s.seenState(context.Background(), "hit:0:1"); tries != 0 || !s.backoffTil.After(now) {
			t.Fatalf("%s: tries %d, backoff until %v", name, tries, s.backoffTil)
		}
	}
}

func TestAFillingSeriesGoesBehindOtherRequests(t *testing.T) {
	ctx := context.Background()
	s := &Service{}
	s.noteSearched(ctx, show(), Copied)
	queries := []Query{show(), {TMDB: 603, Movie: true, Request: true}, {TMDB: 604, Movie: true}}
	s.order(ctx, queries)
	if queries[0].TMDB != 603 || queries[1].TMDB != 1396 || queries[2].TMDB != 604 {
		t.Fatal(queries)
	}
}

func TestAnUnreadableChannelDoesNotEndASeriesSearch(t *testing.T) {
	tg := &seriesTG{chainTG: chainTG{channel: episodes(1)}, broken: 7}
	now := time.Now()
	s := seriesService(tg, &now)
	s.Lists = memLists{sources: []catalog.Source{{ID: 1, ChannelID: 7, Enabled: true}, {ID: 2, ChannelID: 42, Enabled: true}}}
	var last Outcome
	s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
	s.pass(context.Background())
	if len(tg.got) != 1 || last != Copied {
		t.Fatalf("copied %v, outcome %v", tg.got, last)
	}
}

func TestAFailingPostDoesNotBlockItsEpisode(t *testing.T) {
	bad := episodes(1)[0]
	bad.MessageID = 9
	tg := &seriesTG{chainTG: chainTG{channel: []tguser.SearchHit{bad}}, bad: 9}
	now := time.Now()
	s := seriesService(tg, &now)
	for range 5 {
		s.pass(context.Background())
		now = now.Add(7 * 24 * time.Hour)
	}
	if tg.badTries != 3 {
		t.Fatalf("tried the failing post %d times", tg.badTries)
	}
	tg.channel = append(tg.channel, episodes(1)...)
	s.pass(context.Background())
	if fmt.Sprint(tg.got) != "[1]" {
		t.Fatalf("copied %v", tg.got)
	}
}

func TestOnlyWantedEpisodesAreCopied(t *testing.T) {
	file := func(id int, name, caption string) tguser.SearchHit {
		return tguser.SearchHit{ChannelID: 42, MessageID: id, Name: name, Caption: caption, Video: true, Size: 30}
	}
	tg := &seriesTG{chainTG: chainTG{
		fakeTG: fakeTG{hits: []tguser.SearchHit{file(11, "", "#tm_tv_1396_1_5_en"), file(12, "", "#tm_tv_1396_3_3")}},
		channel: []tguser.SearchHit{
			file(1, "Breaking.Bad.2008.S01E01.mkv", ""), file(2, "Breaking.Bad.2008.S03E01.mkv", ""), file(3, "Breaking.Bad.2008.S03E02.mkv", ""),
			// The hashtag decides, also when the name says something else.
			file(4, "Breaking.Bad.2008.S03E04.mkv", "Breaking Bad 2008 #tm_tv_1396_1_4"),
		},
	}}
	now := time.Now()
	s := seriesService(tg, &now)
	q := show()
	q.Seasons, q.Had = []int{3}, map[Episode]bool{{3, 1}: true}
	s.Want = listWant{q}
	for range 3 {
		s.pass(context.Background())
		now = now.Add(7 * time.Hour)
	}
	if fmt.Sprint(tg.got) != "[3 12]" {
		t.Fatalf("copied %v", tg.got)
	}
}

func TestAskingAgainCopiesWhatLeftTheChannel(t *testing.T) {
	ctx := context.Background()
	store, err := catalog.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for name, kept := range map[string]Store{"in memory": nil, "stored": store} {
		tg := &seriesTG{chainTG: chainTG{channel: episodes(1)}}
		now := time.Now()
		s := seriesService(tg, &now)
		s.Store = kept
		s.pass(ctx)
		s.markSeen(ctx, "#tm_tv_1396_1_1_en", catalog.SeenDone)
		s.markSeen(ctx, "#tm_tv_1396_10_1", catalog.SeenDone)
		now = now.Add(intakeTime + time.Minute)
		s.pass(ctx)
		if len(tg.got) != 1 {
			t.Fatalf("%s: copied %v without being asked", name, tg.got)
		}
		q := show()
		q.Asked = []int{1}
		s.forgetSearch(ctx, q)
		s.pass(ctx)
		if len(tg.got) != 2 {
			t.Fatalf("%s: copied %v after being asked", name, tg.got)
		}
		if state, _ := s.seenState(ctx, "#tm_tv_1396_1_1_en"); state != "" {
			t.Fatalf("%s: the language version is still %q", name, state)
		}
		if state, _ := s.seenState(ctx, "#tm_tv_1396_10_1"); state != catalog.SeenDone {
			t.Fatalf("%s: season 10 was forgotten with season 1", name)
		}
	}
}

func TestACopyThatLeftTheChannelIsMissing(t *testing.T) {
	for name, c := range map[string]struct {
		ready bool
		want  Outcome
	}{"still there": {true, Have}, "removed": {false, Missing}} {
		tg := &seriesTG{chainTG: chainTG{channel: episodes(1)}}
		tg.ready = map[string]bool{"#tm_tv_1396_1_1": c.ready}
		now := time.Now()
		s := seriesService(tg, &now)
		q := show()
		q.Had = map[Episode]bool{}
		s.Want = listWant{q}
		s.markSeen(context.Background(), "#tm_tv_1396_1_1", catalog.SeenDone)
		now = now.Add(intakeTime)
		var last Outcome
		s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
		s.pass(context.Background())
		if last != c.want || len(tg.got) != 0 {
			t.Errorf("%s: outcome %v, copied %v", name, last, tg.got)
		}
	}
}

func TestACopyOnItsWayIsNotCopiedTwice(t *testing.T) {
	ctx := context.Background()
	store, err := catalog.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for name, kept := range map[string]Store{"in memory": nil, "stored": store} {
		tg := &seriesTG{chainTG: chainTG{channel: episodes(1)}}
		tg.ready = map[string]bool{"#tm_tv_1396_1_1": false}
		now := time.Now()
		s := seriesService(tg, &now)
		s.Store = kept
		q := show()
		q.Had, q.Asked = map[Episode]bool{}, []int{1}
		s.Want = listWant{q}
		var last Outcome
		s.Report = func(_ context.Context, _ Query, o Outcome) { last = o }
		s.pass(ctx)
		now = now.Add(15 * time.Minute)
		s.pass(ctx)
		if last != Have {
			t.Errorf("%s: a copy that is not in the channel yet is reported as %v", name, last)
		}
		s.forgetSearch(ctx, q)
		s.pass(ctx)
		if len(tg.got) != 1 {
			t.Errorf("%s: asking again copied %v", name, tg.got)
		}
		// It was in the library and somebody removed it, so it is not on its way.
		q.Back = []Episode{{1, 1}}
		s.forgetSearch(ctx, q)
		s.pass(ctx)
		if len(tg.got) != 2 {
			t.Errorf("%s: a removed file did not come back: %v", name, tg.got)
		}
	}
}

func TestTheDayASeriesStartedDoesNotRestartItsSchedule(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	s := seriesService(&seriesTG{}, &now)
	newest, started := show(), show()
	newest.Release, started.Release = now.AddDate(0, 0, -1), now.AddDate(-5, 0, 0)
	s.noteSearched(ctx, newest, Missing)
	for range 2 {
		if !s.coolingDown(ctx, started) || !s.coolingDown(ctx, newest) {
			t.Fatal("the series is due again though nothing came out")
		}
	}
	s.noteSearched(ctx, started, Missing)
	if !s.coolingDown(ctx, newest) {
		t.Fatal("a search by the first day restarted the schedule")
	}
}

func TestANewEpisodeIsSearchedSoon(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := seriesService(&seriesTG{}, &now)
	q := show()
	q.Release = now.AddDate(0, 0, -30)
	s.noteSearched(ctx, q, Missing)
	now = now.AddDate(0, 0, 20)
	s.noteSearched(ctx, q, Missing)
	now = now.AddDate(0, 0, 1)
	if !s.coolingDown(ctx, q) {
		t.Fatal("an old series is due the next day")
	}
	q.Release = now
	if s.coolingDown(ctx, q) {
		t.Fatal("a new episode waits for the slow schedule")
	}
	s.noteSearched(ctx, q, Missing)
	if !s.coolingDown(ctx, q) {
		t.Fatal("the same episode is due again at once")
	}
}
