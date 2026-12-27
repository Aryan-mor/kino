package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/share"
	"github.com/Aryan-mor/kino/internal/tgsetup"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// libraryShare runs the actions that let another Telegram account use the library.
type libraryShare struct {
	service *share.Service // nil when accounts are off
	users   *tguser.Manager
	login   func(r *http.Request, action string, body map[string]any) (any, error)
	jobs    *panelJobs
	cat     *catalog.Catalog
	news    *newsfeed.Service
	home    int64
	envPath string
}

func newLibraryShare(users *tguser.Manager, ctl *accountControl, jobs *panelJobs, cat *catalog.Catalog, news *newsfeed.Service, main, home int64, envPath string) *libraryShare {
	s := &libraryShare{users: users, login: ctl.do, jobs: jobs, cat: cat, news: news, home: home, envPath: envPath}
	if users != nil {
		s.service = &share.Service{Accounts: users, Main: main, Pause: tgsetup.NewBotPause}
	}
	return s
}

func (s *libraryShare) do(r *http.Request, action string, body map[string]any) (any, error) {
	if s.service == nil {
		return nil, errors.New("Telegram accounts are not available")
	}
	ctx := tguser.Prioritise(r.Context())
	switch action {
	case "invite":
		return s.service.Invite(ctx)
	case "members":
		people, err := s.service.Members(ctx)
		return map[string]any{"members": people}, err
	case "admit":
		return nil, s.service.Admit(ctx, int64(number(body["user_id"])))
	case "bots":
		names, _ := body["usernames"].(string)
		list := strings.FieldsFunc(names, func(c rune) bool { return strings.ContainsRune(" ,\r\n\t", c) })
		if len(list) == 0 {
			return nil, errors.New("type the username of a bot")
		}
		return nil, s.service.AddBots(ctx, list)
	case "login":
		phone, _ := body["phone"].(string)
		if phone == "" {
			return s.login(r, "login", body)
		}
		return s.users.BeginGuestLogin(ctx, phone, s.service.Welcome)
	case "own-bots":
		bots, err := s.service.OwnBots(ctx, int64(number(body["user_id"])))
		return map[string]any{"bots": bots}, err
	case "switch":
		var chosen []string
		if list, sent := body["reuse"]; sent {
			var err error
			if chosen, err = stringList(list); err != nil {
				return nil, err
			}
		}
		return nil, s.startSwitch(share.Move{
			To: int64(number(body["user_id"])), Bots: int(number(body["bots"])), Reuse: chosen,
		})
	default:
		return nil, errors.New("unknown action")
	}
}

func (s *libraryShare) startSwitch(move share.Move) error {
	return s.jobs.start(func(ctx context.Context, progress panel.Step) (any, error) {
		others, err := s.otherChannels(ctx)
		if err != nil {
			return nil, err
		}
		found, err := s.service.Switch(ctx, move, others, tgsetup.Step(progress))
		if err != nil {
			return nil, err
		}
		if err := s.unpinNews(ctx); err != nil {
			return nil, err
		}
		// The old bots stay in the file until here, so a switch that failed changes nothing.
		if err := setup.UpdateEnv(s.envPath, map[string]string{"TELEGRAM_BOT_TOKENS": strings.Join(found.Tokens, ",")}); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "restart": true}, nil
	})
}

// botPromoter makes a bot an admin of a channel with whichever signed-in account may do it.
// Without accounts there is none.
func botPromoter(users *tguser.Manager) func(context.Context, int64, string) error {
	if users == nil {
		return nil
	}
	return func(ctx context.Context, channel int64, username string) error {
		err := (&share.Service{Accounts: users, Main: channel}).AddBots(ctx, []string{username})
		if tgsetup.IsTooNewAdmin(err) {
			return fmt.Errorf("Telegram does not let this account add admins yet. Ask the owner of the channel to add @%s", username)
		}
		return err
	}
}

// unpinNews lets news use any signed-in account. A choice from before the switch would stop the news
// once the old account signs out.
func (s *libraryShare) unpinNews(ctx context.Context) error {
	if s.news == nil {
		return nil
	}
	return setNewsUser(ctx, s.news, 0)
}

// otherChannels are the channels the bots work in besides the library. Home videos are personal, so
// only the bots go there.
func (s *libraryShare) otherChannels(ctx context.Context) ([]share.Channel, error) {
	mirrors, err := s.cat.Mirrors(ctx)
	if err != nil {
		return nil, err
	}
	var out []share.Channel
	for _, m := range mirrors {
		out = append(out, share.Channel{ID: m.ChannelID, Title: m.Title})
	}
	if channel, made := subtitleChannel(ctx, s.cat); made {
		out = append(out, share.Channel{ID: channel.ID, Title: channel.Title})
	}
	if s.home != 0 {
		out = append(out, share.Channel{ID: s.home, Title: "Home videos", BotsOnly: true})
	}
	return out, nil
}
