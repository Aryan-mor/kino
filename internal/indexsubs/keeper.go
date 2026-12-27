// Package indexsubs keeps one library bot subscribed at an index bot, and hears what the index
// announces.
package indexsubs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/Aryan-mor/kino/internal/hold"
	"github.com/Aryan-mor/kino/internal/indextalk"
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
	ReadyBotIDs() []int64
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
	// refused are the bots Telegram did not let write to the index.
	refused map[int64]bool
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
	// Left is what replaced bots are still subscribed to, by bot.
	Left map[int64][]string `json:"left,omitempty"`
}

// movedTo hands the subscribing over to another bot. What the old one holds is kept to be
// dropped, and what the new one still holds from before is its own again.
func (r record) movedTo(bot int64) record {
	left := maps.Clone(r.Left)
	if left == nil {
		left = map[int64][]string{}
	}
	if r.Bot != 0 && len(r.Patterns) > 0 {
		left[r.Bot] = r.Patterns
	}
	r.Bot, r.Patterns = bot, left[bot]
	delete(left, bot)
	r.Left = left
	return r
}

// Listen hears the announcements for what was subscribed before. Call it before the bots listen,
// or what arrived while the program was off is taken for what a person wrote.
func (k *Keeper) Listen(ctx context.Context) {
	r := k.load(ctx)
	if r.Bot == 0 {
		return
	}
	// A replaced bot is heard too, so that its announcements are not taken for answers.
	for _, bot := range append(slices.Collect(maps.Keys(r.Left)), r.Bot) {
		if err := k.listen(bot, r.IndexID); err != nil {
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

func (k *Keeper) listen(bot, indexID int64) error {
	// Hearing reads the catalog, which must not hold up the bot's updates.
	return k.Bots.OnNotice(bot, indexID, k.Prefix, func(text string) { go k.hearAs(bot, text) })
}

// hearAs reads an announcement sent to a bot. A replaced bot is announced to until it is
// unsubscribed, which the subscribing one already hears.
func (k *Keeper) hearAs(bot int64, text string) {
	if k.load(context.Background()).Bot == bot {
		k.Hear(text)
	}
}

// gone reports that the subscribing bot stayed away too long while another one is ready. What it
// subscribed to stays on the index.
func (k *Keeper) gone(botID int64) bool {
	if k.Bots.BotReady(botID) {
		k.away = 0
		return false
	}
	k.away++
	return k.away > movedAfter && k.ready() != 0
}

// ready is a connected bot that was not refused, or 0. Once all of them were, they are tried
// again, because the bot mode may have been turned on since.
func (k *Keeper) ready() int64 {
	ids := k.Bots.ReadyBotIDs()
	for _, id := range ids {
		if !k.refused[id] {
			return id
		}
	}
	if len(ids) > 0 {
		clear(k.refused)
	}
	return 0
}

// sync drops the subscriptions nobody wants and adds the missing ones, a few at a time.
func (k *Keeper) sync(ctx context.Context) error {
	wanted, err := k.Wanted(ctx)
	if err != nil {
		return err
	}
	r := k.load(ctx)
	if r.Bot == 0 || k.listen(r.Bot, r.IndexID) != nil || k.gone(r.Bot) || k.refused[r.Bot] && k.ready() != 0 {
		if len(wanted) == 0 {
			return nil
		}
		if r, err = k.choose(ctx, r); err != nil || r.Bot == 0 {
			return err
		}
	}
	if k.Max > 0 {
		wanted = wanted[:min(len(wanted), k.Max)]
	}
	left, err := k.change(ctx, &r, wanted)
	if err != nil {
		k.noteRefusal(r.Bot, err)
		return err
	}
	return k.leave(ctx, &r, left)
}

// noteRefusal remembers a bot that is not let write to the index.
func (k *Keeper) noteRefusal(bot int64, err error) {
	if !indextalk.BotRefused(err) {
		return
	}
	if k.refused == nil {
		k.refused = map[int64]bool{}
	}
	k.refused[bot] = true
}

// choose takes a connected bot to subscribe with, in place of the one of the record.
func (k *Keeper) choose(ctx context.Context, old record) (record, error) {
	bot := k.ready()
	if bot == 0 {
		return record{}, nil
	}
	id, err := k.Bots.BotUserID(ctx, bot, k.Index)
	if err != nil {
		return record{}, fmt.Errorf("find the index bot: %w", err)
	}
	r := old.movedTo(bot)
	r.Index, r.IndexID = k.Index, id
	if err := k.listen(r.Bot, r.IndexID); err != nil {
		return record{}, err
	}
	return r, k.save(ctx, r)
}

// change brings the subscribing bot up to date, and returns how many changes the round has left.
func (k *Keeper) change(ctx context.Context, r *record, wanted []string) (int, error) {
	tg := asBot{k.Bots, r.Bot}
	left, err := k.drop(ctx, tg, r.Patterns, wanted, changesPerRound, func(rest []string) error {
		r.Patterns = rest
		return k.save(ctx, *r)
	})
	if err != nil {
		return 0, err
	}
	return k.add(ctx, tg, r, wanted, left)
}

// leave unsubscribes replaced bots once they are back.
func (k *Keeper) leave(ctx context.Context, r *record, left int) error {
	for bot, held := range maps.Clone(r.Left) {
		if !k.Bots.BotReady(bot) || k.refused[bot] {
			continue
		}
		var err error
		left, err = k.drop(ctx, asBot{k.Bots, bot}, held, nil, left, func(rest []string) error {
			if len(rest) == 0 {
				delete(r.Left, bot)
			} else {
				r.Left[bot] = rest
			}
			return k.save(ctx, *r)
		})
		if err != nil {
			k.noteRefusal(bot, err)
			return err
		}
	}
	return nil
}

// drop unsubscribes what a bot holds and is not to be kept, and returns how many changes are left.
// dropped is told what the bot still holds after each one.
func (k *Keeper) drop(ctx context.Context, tg Talker, held, keep []string, left int, dropped func([]string) error) (int, error) {
	for _, item := range slices.Clone(held) {
		if left == 0 || slices.Contains(keep, item) {
			continue
		}
		if err := k.Unsubscribe(ctx, tg, item); err != nil {
			return 0, err
		}
		left--
		held = slices.DeleteFunc(held, func(p string) bool { return p == item })
		if err := dropped(held); err != nil {
			return 0, err
		}
		k.Log.Info("unsubscribed", "index", k.Index, "from", item)
	}
	return left, nil
}

// add subscribes to what is wanted and not subscribed yet.
func (k *Keeper) add(ctx context.Context, tg Talker, r *record, wanted []string, left int) (int, error) {
	for _, item := range wanted {
		if left == 0 {
			break
		}
		if slices.Contains(r.Patterns, item) {
			continue
		}
		if err := k.Subscribe(ctx, tg, item); err != nil {
			return 0, err
		}
		left--
		r.Patterns = append(r.Patterns, item)
		if err := k.save(ctx, *r); err != nil {
			return 0, err
		}
		k.Log.Info("subscribed", "index", k.Index, "to", item)
		if k.Added != nil {
			k.Added(item)
		}
	}
	return left, nil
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
