package indexsubs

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

func (f *fakeBots) ReadyBotIDs() []int64 {
	if f.away {
		return []int64{6}
	}
	return []int64{5, 6}
}

func (f *fakeBots) BotReady(id int64) bool { return !f.away || id != 5 }

func (f *fakeBots) BotUserID(context.Context, int64, string) (int64, error) { return 77, nil }

func (f *fakeBots) TalkToBotAs(_ context.Context, _ int64, _, text string, _ time.Duration) (string, error) {
	f.sent = append(f.sent, text)
	return "", nil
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
	wanted := strings.Fields("1 2 3 4 5 6 7")
	var added []string
	send := func(command string) func(context.Context, Talker, string) error {
		return func(ctx context.Context, tg Talker, item string) error {
			_, err := tg.TalkToBot(ctx, "index", command+item, time.Second)
			return err
		}
	}
	k := &Keeper{
		Index: "index", Key: "subs", Bots: bots, State: memState{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wanted:    func(context.Context) ([]string, error) { return wanted, nil },
		Subscribe: send("+"), Unsubscribe: send("-"),
		Added: func(item string) { added = append(added, item) },
	}
	sync := func() {
		t.Helper()
		if err := k.sync(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// A few a round, and each once.
	sync()
	if len(bots.sent) != changesPerRound {
		t.Fatalf("sent %q", bots.sent)
	}
	sync()
	if len(bots.sent) != 7 || bots.sent[0] != "+1" || len(added) != 7 {
		t.Fatalf("sent %q, added %q", bots.sent, added)
	}

	bots.sent = nil
	wanted = []string{"1", "8"}
	sync()
	sync()
	if fmt.Sprint(bots.sent) != "[-2 -3 -4 -5 -6 -7 +8]" {
		t.Fatalf("sent %q", bots.sent)
	}

	// Another bot starts over, because the subscriptions belonged to the one that left.
	bots.sent, bots.gone = nil, true
	if err := k.sync(ctx); err == nil || len(bots.sent) != 0 {
		t.Fatalf("sent %q, err %v", bots.sent, err)
	}
	bots.gone = false
	sync()
	if len(bots.sent) != 0 {
		t.Fatalf("sent %q", bots.sent)
	}

	// A bot that stays away hands over, but not at the first round.
	bots.away = true
	for range movedAfter {
		sync()
	}
	if len(bots.sent) != 0 {
		t.Fatalf("moved early: %q", bots.sent)
	}
	sync()
	if len(bots.sent) != 2 || k.load(ctx).Bot != 6 {
		t.Fatalf("sent %q, bot %d", bots.sent, k.load(ctx).Bot)
	}

	var heard []string
	k.Hear = func(text string) { heard = append(heard, text) }
	k.hearAs(5, "old")
	k.hearAs(6, "new")
	if fmt.Sprint(heard) != "[new]" {
		t.Fatalf("heard %q", heard)
	}

	// Once the old bot is back, what it still holds is dropped.
	bots.sent, bots.away = nil, false
	sync()
	if fmt.Sprint(bots.sent) != "[-1 -8]" || len(k.load(ctx).Left) != 0 || k.load(ctx).Bot != 6 {
		t.Fatalf("sent %q, record %+v", bots.sent, k.load(ctx))
	}
}

func TestARefusedBotHandsOver(t *testing.T) {
	ctx := context.Background()
	var asked []int64
	k := &Keeper{
		Index: "index", Key: "subs", Bots: &fakeBots{}, State: memState{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wanted: func(context.Context) ([]string, error) { return []string{"1"}, nil },
		Subscribe: func(_ context.Context, tg Talker, _ string) error {
			id := tg.(asBot).id
			asked = append(asked, id)
			if id == 5 {
				return errors.New("rpc error: USER_BOT_TO_BOT_DISABLED")
			}
			return nil
		},
	}
	if err := k.sync(ctx); err == nil {
		t.Fatal("the refusal was lost")
	}
	if err := k.sync(ctx); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(asked) != "[5 6]" || k.load(ctx).Bot != 6 {
		t.Fatalf("asked %v, bot %d", asked, k.load(ctx).Bot)
	}
}
