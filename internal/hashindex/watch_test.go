package hashindex

import (
	"context"
	"fmt"
	"io"
	"log/slog"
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
