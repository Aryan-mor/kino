package hashindex

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
)

func TestWhatIsSubscribedAndAnnounced(t *testing.T) {
	var told []Title
	w := &Watcher{
		Index: "index", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wanted:    func(context.Context) ([]Title, error) { return []Title{{TMDB: 1}, {TMDB: 603, Movie: true}}, nil },
		Announced: func(t Title) { told = append(told, t) },
		Skip:      func(channel string) bool { return channel == "mine" },
	}
	k := w.Keeper()
	patterns, err := k.Wanted(context.Background())
	if err != nil || fmt.Sprint(patterns) != "[#tm_tv_1_* #tm_m_603]" {
		t.Fatalf("patterns %q, err %v", patterns, err)
	}
	for _, p := range patterns {
		k.Added(p)
	}
	if fmt.Sprint(told) != "[{1 false} {603 true}]" {
		t.Fatalf("told %v after subscribing", told)
	}

	told = nil
	k.Hear(NoticePrefix + "\nhttps://t.me/a/1 video #tm_tv_1_1_1_en\nhttps://t.me/a/2 video #tm_tv_1_1_2\n" +
		"https://t.me/a/3 video #tm_m_603_fa\nhttps://t.me/Mine/4 video #tm_tv_9_1_1")
	if fmt.Sprint(told) != "[{1 false} {603 true}]" {
		t.Fatalf("told %v", told)
	}
}

func TestSubtitlesShareTheSubscriptionsWithTheTitles(t *testing.T) {
	var titles []Title
	for i := range maxSubscriptions {
		titles = append(titles, Title{TMDB: i + 1, Movie: true})
	}
	subtitles := []string{"#sub_tm_tv_7_*_fa_*", "#sub_tm_tv_7_*_fa_*", "#sub_tm_m_8_fa_*"}
	var told []Title
	var heard []string
	w := &Watcher{
		Index: "index", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wanted:             func(context.Context) ([]Title, error) { return titles, nil },
		Announced:          func(t Title) { told = append(told, t) },
		Subtitles:          func(context.Context) ([]string, error) { return slices.Clone(subtitles), nil },
		AnnouncedSubtitles: func(tags []string) { heard = append(heard, tags...) },
	}
	k := w.Keeper()
	patterns, err := k.Wanted(context.Background())
	// The repeat takes no room, and the titles give up only as much as the subtitles need.
	if err != nil || len(patterns) != maxSubscriptions || patterns[maxSubscriptions-3] != "#tm_m_498" ||
		fmt.Sprint(patterns[maxSubscriptions-2:]) != "[#sub_tm_tv_7_*_fa_* #sub_tm_m_8_fa_*]" {
		t.Fatalf("%d patterns ending in %q, err %v", len(patterns), patterns[len(patterns)-3:], err)
	}

	subtitles = nil
	for i := range subtitleRoom + 50 {
		subtitles = append(subtitles, fmt.Sprintf("#sub_tm_m_%d_fa_*", i))
	}
	patterns, err = k.Wanted(context.Background())
	if err != nil || patterns[maxSubscriptions-subtitleRoom-1] != "#tm_m_400" || patterns[maxSubscriptions-subtitleRoom] != "#sub_tm_m_0_fa_*" {
		t.Fatalf("the titles left no room for the subtitles, err %v", err)
	}

	k.Added("#sub_tm_m_8_fa_*")
	k.Hear(NoticePrefix + "\nhttps://t.me/a/1 document #sub_tm_m_8_fa_s9\nhttps://t.me/a/2 video #tm_m_603")
	if fmt.Sprint(told) != "[{603 true}]" || fmt.Sprint(heard) != "[#sub_tm_m_8_fa_s9]" {
		t.Fatalf("told %v, heard %v", told, heard)
	}
}
