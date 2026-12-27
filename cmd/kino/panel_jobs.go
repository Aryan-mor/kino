package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/joho/godotenv"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/share"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsetup"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// panelJobs runs one create-mirror or create-bot job at a time and keeps its progress.
type panelJobs struct {
	mu      sync.Mutex
	running bool
	kind    string
	steps   []panel.JobLine
	errText string
	// restart stays true once any job saved a new bot. start does not clear it: the restart is
	// still owed until the program starts again, which also resets this value.
	restart bool
	result  any
	owned   any
	draft   *tgsetup.Found
	// draftBy is the account that owns the bots of draft.
	draftBy int64
}

func (j *panelJobs) view() panel.JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	progress := append([]panel.JobLine{}, j.steps...)
	if progress == nil {
		progress = []panel.JobLine{}
	}
	out := panel.JobView{
		Kind: j.kind, Running: j.running, Progress: progress, Error: j.errText, Restart: j.restart, Result: j.result, Owned: j.owned,
	}
	return out
}

func (j *panelJobs) push(text, state string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.steps) > 0 && j.steps[len(j.steps)-1].State == "wait" {
		j.steps[len(j.steps)-1] = panel.JobLine{Text: text, State: state}
		return
	}
	j.steps = append(j.steps, panel.JobLine{Text: text, State: state})
}

func (j *panelJobs) start(work func(context.Context, panel.Step) (any, error)) error {
	return j.startKind("", work)
}

func (j *panelJobs) startKind(kind string, work func(context.Context, panel.Step) (any, error)) error {
	j.mu.Lock()
	if j.running {
		j.mu.Unlock()
		return panel.ErrBusy
	}
	j.running = true
	j.kind = kind
	j.steps = []panel.JobLine{{Text: "Starting", State: "wait"}}
	j.errText = ""
	j.result = nil
	j.owned = nil
	j.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(tguser.Prioritise(context.Background()), 30*time.Minute)
		defer cancel()
		res, err := work(ctx, j.push)
		j.finish(res, err)
	}()
	return nil
}

func (j *panelJobs) finish(res any, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.running = false
	j.owned = nil
	if err != nil {
		j.errText = err.Error()
		for i := range j.steps {
			if j.steps[i].State == "wait" {
				j.steps[i].State = "bad"
			}
		}
	}
	if m, ok := res.(map[string]any); ok {
		if v, _ := m["restart"].(bool); v {
			j.restart = true
		}
		if owned, ok := m["owned"]; ok {
			j.owned = owned
			delete(m, "owned")
		}
		j.result = m
		return
	}
	j.result = res
}

func (j *panelJobs) mirrorCreate(cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, envPath string, main int64) func(*http.Request, map[string]any) (any, error) {
	return func(_ *http.Request, body map[string]any) (any, error) {
		if users == nil {
			return nil, errors.New("sign in a Telegram account first")
		}
		title, _ := body["title"].(string)
		title = strings.TrimSpace(title)
		if title == "" {
			return nil, errors.New("give the mirror a name")
		}
		public := true
		if v, ok := body["public"].(bool); ok {
			public = v
		}
		preferred, _ := body["username"].(string)
		kinds, err := kindList(body["kinds"])
		if err != nil {
			return nil, err
		}
		// Every connected bot becomes an admin. "new" also makes one more bot for the pool.
		fresh := false
		if v, _ := body["bot"].(string); strings.TrimSpace(v) == "new" {
			fresh = true
		}
		return nil, j.start(func(ctx context.Context, progress panel.Step) (any, error) {
			return createMirror(ctx, cat, pool, users, envPath, main, title, public, preferred, kinds, fresh, progress)
		})
	}
}

func (j *panelJobs) botCreate(users *tguser.Manager, envPath string, main int64) func(*http.Request, string, map[string]any) (any, error) {
	if users == nil {
		return func(*http.Request, string, map[string]any) (any, error) {
			return nil, errors.New("sign in a Telegram account first")
		}
	}
	return j.botActions(users, envPath, main)
}

func (j *panelJobs) botActions(users botAccounts, envPath string, main int64) func(*http.Request, string, map[string]any) (any, error) {
	return func(_ *http.Request, action string, body map[string]any) (any, error) {
		switch action {
		case "create":
			count := int(number(body["count"]))
			if count < 1 || count > 3 {
				return nil, errors.New("choose between 1 and 3 bots")
			}
			return nil, j.start(func(ctx context.Context, progress panel.Step) (any, error) {
				ctx, err := share.Pin(ctx, users, strconv.FormatInt(main, 10))
				if err != nil {
					return nil, err
				}
				runner := &tgsetup.Runner{S: users, Pause: tgsetup.NewBotPause}
				found, err := runner.Create(ctx, tgsetup.CreateOptions{
					Title: "Jellyfin library", Channel: strconv.FormatInt(main, 10), Bots: count,
				}, func(text, state string) { progress(text, state) })
				err = errors.Join(err, found.WaitingError())
				// A bot made before a later step failed is still a working bot of this account.
				// Its token is saved either way, so a failure never leaves a bot nobody can use.
				if len(found.Tokens) > 0 {
					if serr := appendBotTokens(envPath, found.Tokens); serr != nil {
						return nil, errors.Join(err, serr)
					}
				}
				if len(found.Owned) > 0 {
					j.mu.Lock()
					j.draft, j.draftBy = &found, tguser.UserOf(ctx)
					j.mu.Unlock()
					return map[string]any{"owned": ownedView(found.Owned), "kept": found.Bots, "restart": len(found.Tokens) > 0}, err
				}
				if err != nil {
					if len(found.Tokens) > 0 {
						return map[string]any{"restart": true, "bots": found.Bots}, err
					}
					return nil, err
				}
				return map[string]any{"ok": true, "restart": true, "bots": found.Bots}, nil
			})
		case "reuse":
			names, err := stringList(body["usernames"])
			if err != nil || len(names) == 0 {
				return nil, errors.New("pick a bot from the list")
			}
			j.mu.Lock()
			if j.draft == nil || j.draft.ChannelID == 0 {
				j.mu.Unlock()
				return nil, errors.New("there are no bots to choose from")
			}
			draft, owner := *j.draft, j.draftBy
			allowed := map[string]bool{}
			for _, b := range draft.Owned {
				allowed[strings.ToLower(b.Username)] = true
			}
			j.mu.Unlock()
			var chosen []string
			seen := map[string]bool{}
			for _, raw := range names {
				name := strings.TrimPrefix(strings.TrimSpace(raw), "@")
				key := strings.ToLower(name)
				if name == "" || seen[key] {
					continue
				}
				if !allowed[key] {
					return nil, errors.New("pick a bot from the list")
				}
				seen[key] = true
				chosen = append(chosen, name)
			}
			if len(chosen) < 1 || len(chosen) > 3 {
				return nil, errors.New("pick between 1 and 3 bots")
			}
			return nil, j.start(func(ctx context.Context, progress panel.Step) (any, error) {
				runner := &tgsetup.Runner{S: users, Pause: tgsetup.NewBotPause}
				found, err := runner.Reuse(tguser.WithUser(ctx, owner), tgsetup.ReuseOptions{
					ChannelID: draft.ChannelID, Title: draft.Title, Tokens: draft.Tokens, Bots: draft.Bots, Usernames: chosen,
				}, func(text, state string) { progress(text, state) })
				if len(found.Tokens) > 0 {
					if serr := appendBotTokens(envPath, found.Tokens); serr != nil {
						return nil, errors.Join(err, serr)
					}
				}
				if err != nil {
					if len(found.Tokens) > 0 {
						return map[string]any{"restart": true, "bots": found.Bots}, err
					}
					return nil, err
				}
				j.mu.Lock()
				j.draft = nil
				j.mu.Unlock()
				return map[string]any{"ok": true, "restart": true, "bots": found.Bots}, nil
			})
		default:
			return nil, errors.New("unknown action")
		}
	}
}

func ownedView(owned []tgsetup.OwnedBot) []map[string]any {
	out := make([]map[string]any, 0, len(owned))
	for _, b := range owned {
		out = append(out, map[string]any{"username": b.Username, "name": b.Name})
	}
	return out
}

func createMirror(ctx context.Context, cat *catalog.Catalog, pool *tgpool.Pool, users botAccounts, envPath string, main int64, title string, public bool, preferred string, kinds []string, fresh bool, progress panel.Step) (any, error) {
	var row catalog.Mirror
	spec := channelSpec{title: title, preferred: preferred, public: public, fresh: fresh}
	made, err := makeChannel(ctx, pool, users, envPath, main, spec, func(ch tgsetup.Created, _ string) (err error) {
		row, err = cat.AddMirror(ctx, ch.ID, 0, ch.Title, kinds)
		return err
	}, progress)
	if made.result == nil {
		return nil, err
	}
	if err != nil {
		return made.result, err
	}
	if made.username != "" {
		if err := cat.SetMirrorUsername(ctx, row.ID, made.username); err != nil {
			return made.result, err
		}
	}
	if fresh {
		// The new bot joins the pool at the next start. Until then the mirror says so instead of
		// showing a send error.
		_ = cat.SetMirrorError(ctx, row.ID, "waits for a restart: the new bot connects then")
	}
	made.result["id"] = row.ID
	return made.result, nil
}

// channelSpec is what a new channel should be like.
type channelSpec struct {
	title, preferred string
	public           bool
	// fresh makes a new bot for the channel.
	fresh bool
}

// madeChannel is a channel makeChannel made. result is what the panel job answers, and is nil when
// the job failed before there was anything to say.
type madeChannel struct {
	username string
	result   map[string]any
}

// makeChannel makes a channel, muted and archived, with the bots as admins, and hands it to save.
// Until save succeeds a failure removes the channel again.
func makeChannel(ctx context.Context, pool *tgpool.Pool, users botAccounts, envPath string, main int64, spec channelSpec, save func(ch tgsetup.Created, username string) error, progress panel.Step) (madeChannel, error) {
	var made madeChannel
	title, public, preferred, fresh := spec.title, spec.public, spec.preferred, spec.fresh
	ctx, err := share.Pin(ctx, users, strconv.FormatInt(main, 10))
	if err != nil {
		return made, err
	}
	progress("Creating the channel", "wait")
	val, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		return tgsetup.CreateChannel(ctx, api, title, "")
	})
	if err != nil {
		progress("Creating the channel", "bad")
		return made, err
	}
	ch := val.(tgsetup.Created)
	progress("Channel "+ch.Title+" created", "ok")
	// Until the channel is saved, a failure removes the new channel again. Otherwise every retry would
	// leave one more empty channel in the account. A bot made on the way keeps its token either way.
	saved := false
	created := ch
	defer func() {
		if saved {
			return
		}
		progress("Removing the unfinished channel", "wait")
		// Only the account that made the channel can remove it, and the job may be out of time.
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if _, err := users.Run(dctx, func(ctx context.Context, api *tg.Client) (any, error) {
			return nil, tgsetup.DeleteChannel(ctx, api, created.ID, created.AccessHash)
		}); err != nil {
			progress("Could not remove the unfinished channel "+created.Title+": "+err.Error(), "bad")
			return
		}
		progress("Unfinished channel removed", "ok")
	}()

	var username string
	if public {
		progress("Choosing a public name", "wait")
		named, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
			return tgsetup.SetPublicUsername(ctx, api, ch.ID, ch.AccessHash, preferred, title)
		})
		if err != nil {
			progress("Choosing a public name", "bad")
			return made, err
		}
		username, _ = named.(string)
		progress("Public name @"+username, "ok")
	}
	progress("Muting the channel", "wait")
	if _, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		return nil, tgsetup.MuteChannel(ctx, api, ch.ID, ch.AccessHash)
	}); err != nil {
		progress("Could not mute the channel: "+err.Error(), "bad")
	} else {
		progress("Channel muted", "ok")
	}
	progress("Moving the channel to Archive", "wait")
	if _, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		return nil, tgsetup.ArchiveChannel(ctx, api, ch.ID, ch.AccessHash)
	}); err != nil {
		progress("Could not move the channel to Archive: "+err.Error(), "bad")
	} else {
		progress("Channel moved to Archive", "ok")
	}
	link := ""
	if username != "" {
		link = "https://t.me/" + username
	}
	result := map[string]any{"ok": true, "channel_id": ch.ID, "title": ch.Title, "username": username, "link": link}
	made = madeChannel{username: username, result: result}

	if fresh {
		mainCh, err := resolveCreated(ctx, users, main)
		if err != nil {
			return made, err
		}
		runner := &tgsetup.Runner{S: users, Pause: tgsetup.NewBotPause}
		bot, err := runner.NewBotFor(ctx, []tgsetup.Created{mainCh, ch}, func(text, state string) { progress(text, state) })
		if bot.Token != "" {
			result["restart"] = true
			result["bot"] = "@" + bot.Username
			if aerr := appendBotTokens(envPath, []string{bot.Token}); aerr != nil && err == nil {
				err = aerr
			}
		}
		if err != nil {
			return made, err
		}
	}
	if err := promoteAllBots(ctx, users, pool, ch, progress); err != nil {
		return made, err
	}
	if !fresh {
		acceptBot, err := pool.ReadyBot()
		if err != nil {
			return made, err
		}
		got, titleGot, err := pool.AcceptMirror(ctx, acceptBot, ch.ID, username)
		if err != nil {
			return made, err
		}
		ch.ID, ch.Title = got, titleGot
	}
	if err := save(ch, username); err != nil {
		return made, err
	}
	saved = true
	return made, nil
}

func resolveCreated(ctx context.Context, users botAccounts, id int64) (tgsetup.Created, error) {
	val, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		ch, err := tguser.ResolveChannelInput(ctx, api, strconv.FormatInt(id, 10))
		if err != nil {
			return nil, err
		}
		return tgsetup.Created{ID: ch.ID, AccessHash: ch.AccessHash, Title: ch.Title}, nil
	})
	if err != nil {
		return tgsetup.Created{}, err
	}
	return val.(tgsetup.Created), nil
}

func mirrorVisibility(r *http.Request, cat *catalog.Catalog, users *tguser.Manager, body map[string]any) (any, error) {
	if users == nil {
		return nil, errors.New("sign in a Telegram account first")
	}
	id := int64(number(body["id"]))
	if id <= 0 {
		return nil, errors.New("that mirror is not listed")
	}
	public, _ := body["public"].(bool)
	list, err := cat.Mirrors(r.Context())
	if err != nil {
		return nil, err
	}
	var current catalog.Mirror
	found := false
	for _, m := range list {
		if m.ID == id {
			current = m
			found = true
		}
	}
	if !found {
		return nil, errors.New("that mirror is not listed")
	}
	if public == (current.Username != "") {
		// Already in the state asked for. Making a public channel public again would replace its
		// name and break every link people already have.
		return map[string]any{"ok": true, "username": current.Username, "link": mirrorLink(current.Username)}, nil
	}
	name, err := setMirrorPublic(tguser.Prioritise(r.Context()), users, current, public)
	if err != nil {
		return nil, err
	}
	if err := cat.SetMirrorUsername(r.Context(), id, name); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "username": name, "link": mirrorLink(name)}, nil
}

// setMirrorPublic gives a mirror a public name, or takes its name away. It returns the new name.
func setMirrorPublic(ctx context.Context, users botAccounts, m catalog.Mirror, public bool) (string, error) {
	channel := strconv.FormatInt(m.ChannelID, 10)
	ctx, err := share.Pin(ctx, users, channel)
	if err != nil {
		return "", err
	}
	name, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		ch, err := tguser.ResolveChannelInput(ctx, api, channel)
		if err != nil {
			return "", err
		}
		if !public {
			return "", tgsetup.ClearUsername(ctx, api, ch.ID, ch.AccessHash)
		}
		return tgsetup.SetPublicUsername(ctx, api, ch.ID, ch.AccessHash, "", m.Title)
	})
	if err != nil {
		return "", err
	}
	return name.(string), nil
}

func mirrorLink(username string) string {
	if username == "" {
		return ""
	}
	return "https://t.me/" + username
}

func mirrorAdmin(r *http.Request, pool *tgpool.Pool, users *tguser.Manager, body map[string]any) (any, error) {
	if users == nil {
		return nil, errors.New("sign in a Telegram account first")
	}
	channel, _ := body["channel"].(string)
	ctx, err := share.Pin(tguser.Prioritise(r.Context()), users, channel)
	if err != nil {
		return nil, err
	}
	val, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		ch, err := tguser.ResolveChannelInput(ctx, api, channel)
		if err != nil {
			return nil, err
		}
		return tgsetup.Created{ID: ch.ID, AccessHash: ch.AccessHash, Title: ch.Title}, nil
	})
	if err != nil {
		return nil, err
	}
	if err := promoteAllBots(ctx, users, pool, val.(tgsetup.Created), nil); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func poolBotName(pool *tgpool.Pool, id int64) (string, error) {
	if pool == nil || id <= 0 {
		return "", errors.New("that bot is not listed")
	}
	for _, st := range pool.Statuses() {
		if st.ID != id {
			continue
		}
		name := strings.TrimPrefix(st.Username, "@")
		if name == "" {
			return "", errors.New("that bot is not connected yet")
		}
		return name, nil
	}
	return "", errors.New("that bot is not listed")
}

// promoteAllBots makes every connected bot of the pool an admin of the channel. ch holds the access
// hash of one account, so ctx must be pinned to it. The bots then share the copies. A bot that cannot
// be promoted is reported but does not stop the others, as long as one of them is an admin.
func promoteAllBots(ctx context.Context, users botAccounts, pool *tgpool.Pool, ch tgsetup.Created, progress panel.Step) error {
	var names []string
	for _, st := range pool.Statuses() {
		if name := strings.TrimPrefix(st.Username, "@"); st.Ready && name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return errors.New("no bot is connected")
	}
	return promoteBots(ctx, users, pool, names, ch, progress)
}

// promoteBots makes the named bots admins of the channel. ctx must be pinned like for promoteAllBots.
func promoteBots(ctx context.Context, users botAccounts, pool *tgpool.Pool, names []string, ch tgsetup.Created, progress panel.Step) error {
	var failed []string
	for _, name := range names {
		if progress != nil {
			progress("Making @"+name+" an admin", "wait")
		}
		_, err := users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
			u, err := tgsetup.ResolveBot(ctx, api, name)
			if err != nil {
				return nil, err
			}
			return nil, tgsetup.PromoteBot(ctx, api, ch.ID, ch.AccessHash, u)
		})
		if err != nil {
			failed = append(failed, "@"+name+": "+err.Error())
			if progress != nil {
				progress("Making @"+name+" an admin", "bad")
			}
			continue
		}
		if progress != nil {
			progress("@"+name+" is an admin", "ok")
		}
	}
	pool.ForgetMirrorDenials(ch.ID)
	if len(failed) == len(names) {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

func parseBotChoice(v any) (fresh bool, id int64, err error) {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "new" {
			return true, 0, nil
		}
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil || n <= 0 {
			return false, 0, errors.New("choose a bot, or create a new one")
		}
		return false, n, nil
	case float64:
		if int64(x) <= 0 {
			return false, 0, errors.New("choose a bot, or create a new one")
		}
		return false, int64(x), nil
	default:
		return false, 0, errors.New("choose a bot, or create a new one")
	}
}

func stringList(v any) ([]string, error) {
	raw, ok := v.([]any)
	if !ok {
		return nil, errors.New("pick a bot from the list")
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, _ := item.(string)
		if s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func appendBotTokens(path string, extra []string) error {
	if len(extra) == 0 {
		return errors.New("no bot was created")
	}
	m, err := godotenv.Read(path)
	if err != nil {
		return err
	}
	cur, err := config.ParseTokens(m["TELEGRAM_BOT_TOKENS"])
	if err != nil {
		return err
	}
	have := map[int64]bool{}
	for _, t := range cur {
		id, _ := config.BotID(t)
		have[id] = true
	}
	for _, t := range extra {
		id, err := config.BotID(t)
		if err != nil {
			return err
		}
		if have[id] {
			continue
		}
		have[id] = true
		cur = append(cur, t)
	}
	return setup.UpdateEnv(path, map[string]string{"TELEGRAM_BOT_TOKENS": strings.Join(cur, ",")})
}
