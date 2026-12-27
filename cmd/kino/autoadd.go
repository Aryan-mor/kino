package main

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/chanindex"
	"github.com/Aryan-mor/kino/internal/hold"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/tgsource"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// autoAddChannels asks the channel index once a day for each tab that has auto-add on.
// One search message is sent per tab. The signed-in account then opens channels that are not
// already listed and adds one when a recent post looks useful. Channels the index announces in
// between are looked at the same way.
func autoAddChannels(ctx context.Context, cat *catalog.Catalog, sources *tgsource.Service, news *newsfeed.Service, users *tguser.Manager, idx *chanindex.Client, announced <-chan []chanindex.Announced, log *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if !hold.Stopped() {
			work, done := hold.Begin(ctx)
			err := autoAddPass(work, cat, sources, news, users, idx, log)
			cancelled := work.Err() != nil
			done()
			if err != nil && ctx.Err() == nil && !cancelled && log != nil {
				log.Warn("channel auto-add", "err", err)
			}
		}
		// While everything is stopped, announcements wait.
		incoming := announced
		if hold.Stopped() {
			incoming = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-hold.Changed():
		case items := <-incoming:
			work, done := hold.Begin(ctx)
			err := addAnnounced(work, cat, sources, news, users, items, log)
			cancelled := work.Err() != nil
			done()
			if err != nil && ctx.Err() == nil && !cancelled && log != nil {
				log.Warn("announced channels", "err", err)
			}
		}
	}
}

func autoAddPass(ctx context.Context, cat *catalog.Catalog, sources *tgsource.Service, news *newsfeed.Service, users *tguser.Manager, idx *chanindex.Client, log *slog.Logger) error {
	if cat == nil || idx == nil || users == nil {
		return nil
	}
	tabs, err := autoTabs(ctx, sources, news)
	if err != nil {
		return err
	}
	for _, tab := range tabs {
		if err := autoAddTag(ctx, cat, users, idx, log, tab, sources, news); err != nil {
			return err
		}
	}
	return nil
}

// autoTab is a list of channels that has auto-add on.
type autoTab struct {
	// tag is what the channel index calls its channels.
	tag string
	// key is where the daily read of the index is remembered.
	key   string
	rules tgsource.Settings
}

func autoTabs(ctx context.Context, sources *tgsource.Service, news *newsfeed.Service) ([]autoTab, error) {
	var tabs []autoTab
	if sources != nil {
		set, err := sources.Settings(ctx)
		if err != nil {
			return nil, err
		}
		if set.Enabled && set.AutoAdd {
			tabs = append(tabs, autoTab{"direct-file", "chanindex_auto_direct", set})
		}
	}
	if news != nil {
		set, err := news.Settings(ctx)
		if err != nil {
			return nil, err
		}
		if set.Enabled && set.AutoAdd {
			tabs = append(tabs, autoTab{"news", "chanindex_auto_news", setRules(set)})
		}
	}
	return tabs, nil
}

func setRules(set newsfeed.Settings) tgsource.Settings {
	return tgsource.Settings{
		LookBackDays: set.LookBackDays, EveryMinutes: set.EveryMinutes, MinMinutes: set.MinMinutes,
		MinMB: set.MinMB, MaxGB: set.MaxGB, SkipWords: set.SkipWords, OnlyWords: set.OnlyWords,
		NeedTitle: set.NeedTitle, MaxPerDay: set.MaxPerDay, PauseSeconds: set.PauseSeconds,
	}
}

func autoAddTag(ctx context.Context, cat *catalog.Catalog, users *tguser.Manager, idx *chanindex.Client, log *slog.Logger, tab autoTab, sources *tgsource.Service, news *newsfeed.Service) error {
	page, ready, err := autoDue(ctx, cat, tab.key, time.Now())
	if err != nil || !ready {
		return err
	}
	got, err := idx.Search(ctx, tab.tag, page)
	if err != nil {
		return err
	}
	listed, err := listedChannels(ctx, cat, tab.tag)
	if err != nil {
		return err
	}
	added, mine := 0, ownMirror(cat)
	for _, item := range got.Items {
		if !newToTab(item.Ref, listed, mine) || !addIfUseful(ctx, cat, sources, news, users, item.Ref, tab, log) {
			continue
		}
		added++
		listed = append(listed, sourceFromRef(item.Ref))
	}
	next := page + 1
	if got.Pages > 0 && page >= got.Pages {
		next = 1
	}
	if got.Pages == 0 {
		next = 1
	}
	if log != nil {
		log.Info("channel auto-add", "tag", tab.tag, "page", page, "added", added)
	}
	return cat.SetStateValue(ctx, tab.key, fmt.Sprintf("%d %d", time.Now().Unix(), next))
}

// newToTab reports that a channel the index names can be added: it is not listed yet, and it is not
// a mirror of this library, which this library introduced to the index itself.
func newToTab(ref string, listed []catalog.Source, mine func(string) bool) bool {
	return !listedChannel(listed, ref) && !mine(strings.TrimPrefix(ref, "@"))
}

// addIfUseful adds a channel to a tab when a recent post of it looks useful. What fails is logged
// and reports false.
func addIfUseful(ctx context.Context, cat *catalog.Catalog, sources *tgsource.Service, news *newsfeed.Service, users *tguser.Manager, ref string, tab autoTab, log *slog.Logger) bool {
	ok, err := usefulChannel(ctx, users, ref, tab.tag, tab.rules)
	if err != nil {
		if log != nil {
			log.Warn("channel auto-add check", "ref", ref, "err", err)
		}
		return false
	}
	if !ok {
		return false
	}
	if _, err := addDiscoveredChannel(ctx, cat, sources, news, map[string]any{"ref": ref, "tag": tab.tag}); err != nil {
		if log != nil {
			log.Warn("channel auto-add", "ref", ref, "err", err)
		}
		return false
	}
	return true
}

func listedChannels(ctx context.Context, cat *catalog.Catalog, tag string) ([]catalog.Source, error) {
	if tag == "news" {
		return cat.NewsChannels(ctx)
	}
	return cat.Sources(ctx)
}

func sourceFromRef(ref string) catalog.Source {
	ref = strings.TrimSpace(ref)
	if name, ok := strings.CutPrefix(ref, "@"); ok {
		return catalog.Source{Username: name}
	}
	if raw, ok := strings.CutPrefix(ref, "c/"); ok {
		id, _ := strconv.ParseInt(raw, 10, 64)
		return catalog.Source{ChannelID: id}
	}
	return catalog.Source{}
}

func listedChannel(list []catalog.Source, ref string) bool {
	want := sourceFromRef(ref)
	for _, s := range list {
		if want.ChannelID != 0 && s.ChannelID == want.ChannelID {
			return true
		}
		if want.Username != "" && strings.EqualFold(s.Username, want.Username) {
			return true
		}
	}
	return false
}

// autoDue reports the page to ask for, and whether a day has passed since the last ask.
func autoDue(ctx context.Context, cat *catalog.Catalog, key string, now time.Time) (int, bool, error) {
	raw, err := cat.StateValue(ctx, key)
	if err != nil {
		return 0, false, err
	}
	page, ready := autoDueRaw(raw, now)
	return page, ready, nil
}

func autoDueRaw(raw string, now time.Time) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 1, true
	}
	var unix int64
	var page int
	if _, err := fmt.Sscanf(raw, "%d %d", &unix, &page); err != nil || page < 1 {
		return 1, true
	}
	if now.Sub(time.Unix(unix, 0)) < 24*time.Hour {
		return page, false
	}
	return page, true
}

func usefulChannel(ctx context.Context, users *tguser.Manager, ref, tag string, rules tgsource.Settings) (bool, error) {
	input, err := channelLookup(ref)
	if err != nil {
		return false, nil
	}
	id, name, err := tguser.ParseChannelRef(input)
	if err != nil {
		return false, nil
	}
	page, err := users.History(ctx, tguser.SourceRef{ChannelID: id, Username: name}, 0, 20)
	if err != nil {
		return false, err
	}
	if tag == "news" {
		return len(page.Links) > 0, nil
	}
	for _, p := range page.Posts {
		if ok, _ := rules.Wanted(p); ok {
			return true, nil
		}
	}
	return false, nil
}
