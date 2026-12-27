package hashindex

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
	// maxSubscriptions is what the index lets one sender hold. The other titles are still searched
	// on the schedule.
	maxSubscriptions = 500
	// changesPerRound keeps the subscriptions well under the index's limit of messages a minute,
	// which the searches share.
	changesPerRound = 5
	watchEvery      = time.Minute
	// movedAfter is how many rounds the subscribing bot may stay away before another takes over.
	movedAfter = 10
	stateKey   = "hashindex.watch"
)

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

// Watcher keeps a subscription for every title somebody waits for, and tells when the index
// announces a file of one.
type Watcher struct {
	// Index is the username of the index bot.
	Index string
	Bots  Bots
	State State
	// Wanted lists the titles that may still get files.
	Wanted func(context.Context) ([]Title, error)
	// Announced hears of a title with new files. It must not block.
	Announced func(Title)
	// Skip reports channels whose posts are not news, such as this library's own mirrors: what is
	// shared from here is announced back here.
	Skip func(channel string) bool
	// away counts the rounds the subscribing bot was not connected.
	away int
	Log  *slog.Logger
}

// watched is what the index holds for this installation.
// shortcut: an index that loses its subscriptions is not noticed, compare with /subscribe once that
// happens.
type watched struct {
	Index    string   `json:"index"`
	IndexID  int64    `json:"indexId"`
	Bot      int64    `json:"bot"`
	Patterns []string `json:"patterns"`
}

// Listen hears the announcements for what was subscribed before. Call it before the bots listen,
// or what arrived while the program was off is taken for what a person wrote.
func (w *Watcher) Listen(ctx context.Context) {
	if state := w.load(ctx); state.Bot != 0 {
		if err := w.listen(state); err != nil {
			w.Log.Warn("cannot hear the hashtag index", "err", err)
		}
	}
}

// Run keeps the subscriptions up to date until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	tick := time.NewTicker(watchEvery)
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
		if err := w.sync(work); err != nil && work.Err() == nil {
			w.Log.Warn("cannot update the hashtag subscriptions", "err", err)
		}
		done()
	}
}

func (w *Watcher) listen(state watched) error {
	// hear reads the catalog, which must not hold up the bot's updates.
	return w.Bots.OnNotice(state.Bot, state.IndexID, NoticePrefix, func(text string) { go w.hear(text) })
}

// gone reports that the subscribing bot stayed away too long while another one is ready. What it
// subscribed to stays on the index.
func (w *Watcher) gone(botID int64) bool {
	if w.Bots.BotReady(botID) {
		w.away = 0
		return false
	}
	w.away++
	return w.away > movedAfter && w.Bots.ReadyBotID() != 0
}

func (w *Watcher) hear(text string) {
	entries, err := parseNotice(text)
	if err != nil {
		w.Log.Warn("cannot read an announcement of the hashtag index", "err", err)
		return
	}
	w.Log.Info("the hashtag index announced new links", "count", len(entries))
	told := map[Title]bool{}
	for _, e := range entries {
		if w.Skip != nil && w.Skip(e.Channel) {
			continue
		}
		if t, ok := titleOf(e.Tag); ok && !told[t] {
			told[t] = true
			w.Announced(t)
		}
	}
}

// sync drops the subscriptions nobody waits for and adds the missing ones, a few at a time.
func (w *Watcher) sync(ctx context.Context) error {
	titles, err := w.Wanted(ctx)
	if err != nil {
		return err
	}
	state := w.load(ctx)
	if state.Bot == 0 || w.listen(state) != nil || w.gone(state.Bot) {
		if len(titles) == 0 {
			return nil
		}
		if state, err = w.choose(ctx); err != nil || state.Bot == 0 {
			return err
		}
	}
	titles = titles[:min(len(titles), maxSubscriptions)]
	index := &Client{Bot: w.Index, TG: asBot{w.Bots, state.Bot}, Wait: 15 * time.Second}
	left, err := w.drop(ctx, index, &state, titles)
	if err != nil {
		return err
	}
	return w.add(ctx, index, &state, titles, left)
}

// choose takes a connected bot to subscribe with. It has nothing subscribed yet.
func (w *Watcher) choose(ctx context.Context) (watched, error) {
	bot := w.Bots.ReadyBotID()
	if bot == 0 {
		return watched{}, nil
	}
	id, err := w.Bots.BotUserID(ctx, bot, w.Index)
	if err != nil {
		return watched{}, fmt.Errorf("find the index bot: %w", err)
	}
	state := watched{Index: w.Index, IndexID: id, Bot: bot}
	if err := w.listen(state); err != nil {
		return watched{}, err
	}
	return state, w.save(ctx, state)
}

// drop unsubscribes what is not wanted any more, and returns how many changes the round has left.
func (w *Watcher) drop(ctx context.Context, index *Client, state *watched, titles []Title) (int, error) {
	wanted := map[string]bool{}
	for _, t := range titles {
		wanted[t.pattern()] = true
	}
	left := changesPerRound
	for _, pattern := range slices.Clone(state.Patterns) {
		if left == 0 || wanted[pattern] {
			continue
		}
		if err := index.Unsubscribe(ctx, pattern); err != nil {
			return 0, err
		}
		left--
		state.Patterns = slices.DeleteFunc(state.Patterns, func(p string) bool { return p == pattern })
		if err := w.save(ctx, *state); err != nil {
			return 0, err
		}
		w.Log.Info("unsubscribed from the hashtag index", "pattern", pattern)
	}
	return left, nil
}

// add subscribes to the titles that have none yet. Links the index already held are never
// announced, so each new one is reported once to be searched.
func (w *Watcher) add(ctx context.Context, index *Client, state *watched, titles []Title, left int) error {
	for _, t := range titles {
		if left == 0 {
			return nil
		}
		if slices.Contains(state.Patterns, t.pattern()) {
			continue
		}
		if err := index.Subscribe(ctx, t.pattern()); err != nil {
			return err
		}
		left--
		state.Patterns = append(state.Patterns, t.pattern())
		if err := w.save(ctx, *state); err != nil {
			return err
		}
		w.Log.Info("subscribed to the hashtag index", "pattern", t.pattern())
		w.Announced(t)
	}
	return nil
}

// load reads what was subscribed. It is empty for another index, or when nothing can be read.
func (w *Watcher) load(ctx context.Context) watched {
	var state watched
	raw, err := w.State.StateValue(ctx, stateKey)
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &state) != nil || state.Index != w.Index {
		return watched{}
	}
	return state
}

func (w *Watcher) save(ctx context.Context, state watched) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return w.State.SetStateValue(ctx, stateKey, string(raw))
}

// asBot talks as one library bot.
type asBot struct {
	bots Bots
	id   int64
}

func (a asBot) TalkToBot(ctx context.Context, username, text string, wait time.Duration) (string, error) {
	return a.bots.TalkToBotAs(ctx, a.id, username, text, wait)
}
