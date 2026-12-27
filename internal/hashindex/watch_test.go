package hashindex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeBots struct {
	sent []string
	gone bool
	// away is bot 5 not being connected, with bot 6 ready.
	away bool
}

func (f *fakeBots) ReadyBotID() int64 {
	if f.away {
		return 6
	}
	return 5
}

func (f *fakeBots) BotReady(id int64) bool { return !f.away || id != 5 }

func (f *fakeBots) BotUserID(context.Context, int64, string) (int64, error) { return 77, nil }

func (f *fakeBots) TalkToBotAs(_ context.Context, _ int64, _, text string, _ time.Duration) (string, error) {
	f.sent = append(f.sent, text)
	if strings.HasPrefix(text, "/unsubscribe") {
		return "unsubscribed from x", nil
	}
	return "subscribed to x", nil
}

func (f *fakeBots) OnNotice(int64, int64, string, func(string)) error {
	if f.gone {
		return errors.New("that bot is not listed")
	}
	return nil
}

type memState map[string]string

func (m memState) StateValue(_ context.Context, k string) (string, error) { return m[k], nil }

func (m memState) SetStateValue(_ context.Context, k, v string) error { m[k] = v; return nil }

func TestSubscriptionsFollowWhatIsWanted(t *testing.T) {
	ctx := context.Background()
	bots := &fakeBots{}
	var wanted []Title
	for id := 1; id <= 7; id++ {
		wanted = append(wanted, Title{TMDB: id})
	}
	var told []Title
	w := &Watcher{
		Index: "index", Bots: bots, State: memState{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wanted:    func(context.Context) ([]Title, error) { return wanted, nil },
		Announced: func(t Title) { told = append(told, t) },
		Skip:      func(channel string) bool { return channel == "mine" },
	}
	for range 2 {
		if err := w.sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A few a round, and each title once.
	if len(bots.sent) != 7 || bots.sent[0] != "/subscribe #tm_tv_1_*" || len(told) != 7 {
		t.Fatalf("sent %q, told %d", bots.sent, len(told))
	}

	bots.sent, told = nil, nil
	wanted = []Title{{TMDB: 1}, {TMDB: 603, Movie: true}}
	for range 2 {
		if err := w.sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(bots.sent) != 7 || bots.sent[0] != "/unsubscribe #tm_tv_2_*" || bots.sent[6] != "/subscribe #tm_m_603" {
		t.Fatalf("sent %q", bots.sent)
	}

	told = nil
	w.hear(NoticePrefix + "\nhttps://t.me/a/1 video #tm_tv_1_1_1_en\nhttps://t.me/a/2 video #tm_tv_1_1_2\n" +
		"https://t.me/a/3 video #tm_m_603_fa\nhttps://t.me/Mine/4 video #tm_tv_9_1_1")
	if fmt.Sprint(told) != "[{1 false} {603 true}]" {
		t.Fatalf("told %v", told)
	}

	// Another bot starts over, because the subscriptions belonged to the one that left.
	bots.sent, bots.gone = nil, true
	if err := w.sync(ctx); err == nil || len(bots.sent) != 0 {
		t.Fatalf("sent %q, err %v", bots.sent, err)
	}
	bots.gone = false
	if err := w.sync(ctx); err != nil || len(bots.sent) != 0 {
		t.Fatalf("sent %q, err %v", bots.sent, err)
	}

	// A bot that stays away hands over, but not at the first round.
	bots.away = true
	for range movedAfter {
		if err := w.sync(ctx); err != nil || len(bots.sent) != 0 {
			t.Fatalf("moved early: %q, err %v", bots.sent, err)
		}
	}
	if err := w.sync(ctx); err != nil || len(bots.sent) != 2 || w.load(ctx).Bot != 6 {
		t.Fatalf("sent %q, bot %d, err %v", bots.sent, w.load(ctx).Bot, err)
	}
}
