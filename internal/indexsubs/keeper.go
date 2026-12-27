// Package indexsubs keeps one library bot subscribed at an index bot, and hears what the index
// announces.
package indexsubs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/hold"
)

const (
	// changesPerRound keeps the subscriptions well under an index's limit of messages, which the
	// searches share.
	changesPerRound = 5
	every           = time.Minute
	// movedAfter is how many rounds the subscribing bot may stay away before another takes over.
	movedAfter = 10
)

// Talker sends a message to a bot and returns its answer.
type Talker interface {
	TalkToBot(ctx context.Context, username, text string, wait time.Duration) (string, error)
}

// Bots are the library bots. A subscription belongs to the bot that asked for it, so one bot does
// all of it. *tgpool.Pool is one.
type Bots interface {
	ReadyBotID() int64
	BotReady(botID int64) bool
	BotUserID(ctx context.Context, botID int64, username string) (int64, error)
	TalkToBotAs(ctx context.Context, botID int64, username, text string, wait time.Duration) (string, error)
	OnNotice(botID, from int64, prefix string, fn func(string)) error
}

// State keeps what was subscribed across restarts. The catalog implements it.
type State interface {
	StateValue(ctx context.Context, key string) (string, error)
	SetStateValue(ctx context.Context, key, value string) error
}

// Keeper keeps the subscriptions at one index bot the same as what is wanted.
type Keeper struct {
	// Index is the username of the index bot.
	Index string
	// Key is where State keeps what was subscribed.
	Key string
	// Prefix is how an announcement starts.
	Prefix string
	Bots   Bots
	State  State
	// Max is how many subscriptions the index lets one sender hold. Zero is no limit.
	Max int
	// Wanted lists what to be subscribed to, the most wanted first.
	Wanted func(context.Context) ([]string, error)
	// Subscribe and Unsubscribe send one change, talking as the library bot that holds them all.
	Subscribe   func(ctx context.Context, tg Talker, item string) error
	Unsubscribe func(ctx context.Context, tg Talker, item string) error
	// Added hears of a new subscription. It may be nil.
	Added func(item string)
	// Hear reads an announcement.
	Hear func(text string)
	Log  *slog.Logger

	// away counts the rounds the subscribing bot was not connected.
	away int
}

// record is what the index holds for this installation.
// shortcut: an index that loses its subscriptions is not noticed, compare with its list once that
// happens.
type record struct {
	Index   string `json:"index"`
	IndexID int64  `json:"indexId"`
	Bot     int64  `json:"bot"`
	// Patterns are the hashtags or tags that were subscribed to.
	Patterns []string `json:"patterns"`
}

// Listen hears the announcements for what was subscribed before. Call it before the bots listen,
// or what arrived while the program was off is taken for what a person wrote.
func (k *Keeper) Listen(ctx context.Context) {
	if r := k.load(ctx); r.Bot != 0 {
		if err := k.listen(r); err != nil {
			k.Log.Warn("cannot hear an index", "index", k.Index, "err", err)
		}
	}
}

// Run keeps the subscriptions up to date until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if hold.Stopped() {
			continue
		}
		work, done := hold.Begin(ctx)
		if err := k.sync(work); err != nil && work.Err() == nil {
			k.Log.Warn("cannot update the subscriptions", "index", k.Index, "err", err)
		}
		done()
	}
}

func (k *Keeper) listen(r record) error {
	// Hearing can read the catalog, which must not hold up the bot's updates.
	return k.Bots.OnNotice(r.Bot, r.IndexID, k.Prefix, func(text string) { go k.Hear(text) })
}

// gone reports that the subscribing bot stayed away too long while another one is ready. What it
// subscribed to stays on the index.
func (k *Keeper) gone(botID int64) bool {
	if k.Bots.BotReady(botID) {
		k.away = 0
		return false
	}
	k.away++
	return k.away > movedAfter && k.Bots.ReadyBotID() != 0
}

// sync drops the subscriptions nobody wants and adds the missing ones, a few at a time.
func (k *Keeper) sync(ctx context.Context) error {
	wanted, err := k.Wanted(ctx)
	if err != nil {
		return err
	}
	r := k.load(ctx)
	if r.Bot == 0 || k.listen(r) != nil || k.gone(r.Bot) {
		if len(wanted) == 0 {
			return nil
		}
		if r, err = k.choose(ctx); err != nil || r.Bot == 0 {
			return err
		}
	}
	if k.Max > 0 {
		wanted = wanted[:min(len(wanted), k.Max)]
	}
	tg := asBot{k.Bots, r.Bot}
	left, err := k.drop(ctx, tg, &r, wanted)
	if err != nil {
		return err
	}
	return k.add(ctx, tg, &r, wanted, left)
}

// choose takes a connected bot to subscribe with. It has nothing subscribed yet.
func (k *Keeper) choose(ctx context.Context) (record, error) {
	bot := k.Bots.ReadyBotID()
	if bot == 0 {
		return record{}, nil
	}
	id, err := k.Bots.BotUserID(ctx, bot, k.Index)
	if err != nil {
		return record{}, fmt.Errorf("find the index bot: %w", err)
	}
	r := record{Index: k.Index, IndexID: id, Bot: bot}
	if err := k.listen(r); err != nil {
		return record{}, err
	}
	return r, k.save(ctx, r)
}

// drop unsubscribes what is not wanted any more, and returns how many changes the round has left.
func (k *Keeper) drop(ctx context.Context, tg Talker, r *record, wanted []string) (int, error) {
	left := changesPerRound
	for _, item := range slices.Clone(r.Patterns) {
		if left == 0 || slices.Contains(wanted, item) {
			continue
		}
		if err := k.Unsubscribe(ctx, tg, item); err != nil {
			return 0, err
		}
		left--
		r.Patterns = slices.DeleteFunc(r.Patterns, func(p string) bool { return p == item })
		if err := k.save(ctx, *r); err != nil {
			return 0, err
		}
		k.Log.Info("unsubscribed", "index", k.Index, "from", item)
	}
	return left, nil
}

// add subscribes to what is wanted and not subscribed yet.
func (k *Keeper) add(ctx context.Context, tg Talker, r *record, wanted []string, left int) error {
	for _, item := range wanted {
		if left == 0 {
			return nil
		}
		if slices.Contains(r.Patterns, item) {
			continue
		}
		if err := k.Subscribe(ctx, tg, item); err != nil {
			return err
		}
		left--
		r.Patterns = append(r.Patterns, item)
		if err := k.save(ctx, *r); err != nil {
			return err
		}
		k.Log.Info("subscribed", "index", k.Index, "to", item)
		if k.Added != nil {
			k.Added(item)
		}
	}
	return nil
}

// load reads what was subscribed. It is empty for another index, or when nothing can be read.
func (k *Keeper) load(ctx context.Context) record {
	var r record
	raw, err := k.State.StateValue(ctx, k.Key)
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &r) != nil || r.Index != k.Index {
		return record{}
	}
	return r
}

func (k *Keeper) save(ctx context.Context, r record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return k.State.SetStateValue(ctx, k.Key, string(raw))
}

// asBot talks as one library bot.
type asBot struct {
	bots Bots
	id   int64
}

func (a asBot) TalkToBot(ctx context.Context, username, text string, wait time.Duration) (string, error) {
	return a.bots.TalkToBotAs(ctx, a.id, username, text, wait)
}
