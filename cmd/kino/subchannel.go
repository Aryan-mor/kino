package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/hashindex"
	"github.com/Aryan-mor/kino/internal/jellyfin"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subindex"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsetup"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// subChannelKey holds the subtitle channel in the catalog. It is not a mirror: nothing is copied there.
const subChannelKey = "subtitles.channel"

func subtitleChannel(ctx context.Context, cat *catalog.Catalog) (subindex.Channel, bool) {
	raw, err := cat.StateValue(ctx, subChannelKey)
	var channel subindex.Channel
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &channel) != nil {
		return subindex.Channel{}, false
	}
	return channel, channel.ID != 0 && channel.Username != ""
}

func saveSubtitleChannel(ctx context.Context, cat *catalog.Catalog, channel subindex.Channel) error {
	raw, err := json.Marshal(channel)
	if err != nil {
		return err
	}
	return cat.SetStateValue(ctx, subChannelKey, string(raw))
}

// subtitlePoster posts subtitles to the channel of this installation, once the user has made one.
func subtitlePoster(cat *catalog.Catalog, pool *tgpool.Pool, log *slog.Logger) *subindex.Poster {
	return &subindex.Poster{
		Catalog: cat, Send: pool, Log: log,
		Channel: func(ctx context.Context) (subindex.Channel, bool) { return subtitleChannel(ctx, cat) },
	}
}

// sharedIndex looks up the subtitles of other installations. It is nil when the hashtag index is off
// or accounts cannot be used. Each lookup checks that one is signed in, because only an account can
// open the posts.
func sharedIndex(cfg config.Config, pool *tgpool.Pool, users *tguser.Manager, log *slog.Logger) subtitles.SharedSource {
	if cfg.HashtagIndexBot == "" || users == nil {
		return nil
	}
	// One page of answers, and a shorter wait than a search a person watches.
	index := &hashindex.Client{Bot: cfg.HashtagIndexBot, TG: indexTalk(pool, users, log), MaxPages: 1, Wait: 15 * time.Second}
	return &subindex.Source{Index: index, Posts: users, Log: log, Pin: onOneAccount(users)}
}

func onOneAccount(users *tguser.Manager) func(context.Context) context.Context {
	return func(ctx context.Context) context.Context {
		if accounts := users.Healthy(); tguser.UserOf(ctx) == 0 && len(accounts) > 0 {
			return tguser.WithUser(ctx, accounts[0].UserID)
		}
		return ctx
	}
}

// shareBoth hands a found subtitle to every place it is posted to. Either may be nil.
func shareBoth(under func(context.Context, media.File, subtitles.Result), public *subindex.Poster) func(context.Context, media.File, subtitles.Meta, subtitles.Result) {
	return func(ctx context.Context, f media.File, m subtitles.Meta, res subtitles.Result) {
		if under != nil {
			under(ctx, f, res)
		}
		public.Result(ctx, m, res)
	}
}

// shareTracks posts the tracks taken out of a video, one for each language the user chose.
func shareTracks(public *subindex.Poster, languages []string, describe func(context.Context, media.File, jellyfin.Located, string) subtitles.Meta) func(context.Context, media.File, jellyfin.Located, string, []subarchive.Entry) {
	return func(ctx context.Context, f media.File, m jellyfin.Located, userID string, tracks []subarchive.Entry) {
		if _, on := public.Channel(ctx); !on {
			return
		}
		var meta *subtitles.Meta
		var done []string
		for _, t := range tracks {
			code := lang.Normalize(t.Language)
			if !slices.Contains(languages, code) || slices.Contains(done, code) {
				continue
			}
			if meta == nil {
				described := describe(ctx, f, m, userID)
				meta = &described
			}
			done = append(done, code)
			public.Post(ctx, *meta, subindex.Subtitle{Language: code, Format: t.Ext, Text: string(t.Data)})
		}
	}
}

func subtitleChannelView(cat *catalog.Catalog, users *tguser.Manager) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		channel, made := subtitleChannel(ctx, cat)
		// Making the channel and opening what others posted both need a signed-in account.
		view := map[string]any{"available": users != nil}
		if made {
			view["title"], view["username"] = channel.Title, channel.Username
			view["link"] = "https://t.me/" + channel.Username
		}
		return view, nil
	}
}

func (j *panelJobs) subtitleChannelDo(cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, envPath string, main int64) func(*http.Request, string, map[string]any) (any, error) {
	return func(r *http.Request, action string, body map[string]any) (any, error) {
		switch action {
		case "remove":
			// The channel stays on Telegram with what was posted. It is only no longer posted to.
			return nil, cat.SetStateValue(r.Context(), subChannelKey, "")
		case "create":
			if users == nil {
				return nil, errors.New("sign in a Telegram account first")
			}
			if _, made := subtitleChannel(r.Context(), cat); made {
				return nil, errors.New("the subtitle channel exists already")
			}
			title, _ := body["title"].(string)
			if title = strings.TrimSpace(title); title == "" {
				title = "Subtitles " + randomSuffix(6)
			}
			return nil, j.start(func(ctx context.Context, progress panel.Step) (any, error) {
				made, err := makeChannel(ctx, pool, users, envPath, main, channelSpec{title: title, public: true},
					func(ch tgsetup.Created, username string) error {
						return saveSubtitleChannel(ctx, cat, subindex.Channel{ID: ch.ID, Username: username, Title: ch.Title})
					}, progress)
				if made.result == nil {
					return nil, err
				}
				return made.result, err
			})
		default:
			return nil, errors.New("unknown action")
		}
	}
}
