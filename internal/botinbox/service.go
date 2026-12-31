// Package botinbox lets a person send a video to one of the bots, name it by its TMDB id, and have
// it in the library at once.
//
// The talk is short: a video, then an id. The bot asks only for what is missing, such as whether a
// number is a film or a series, or which episode a file is.
package botinbox

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tguser"
)

const (
	// backlog is how many messages and how many finished talks may wait.
	backlog = 1000
	// waitingLimit is how many unnamed videos one chat may hold. The oldest is dropped first, and
	// can still be named by answering it.
	waitingLimit   = 200
	answerTimeout  = time.Minute
	publishTimeout = 30 * time.Minute
	fetchTimeout   = 20 * time.Minute
	fetchWaitLimit = 3
)

// Bot talks to people in private chats.
type Bot interface {
	SendPrivate(ctx context.Context, botID, userID int64, replyTo int, text string, buttons []tgpool.Button) (int, error)
	SetPrivateButtons(ctx context.Context, botID, userID int64, messageID int, buttons []tgpool.Button) error
	AnswerButton(ctx context.Context, botID, queryID int64) error
	AnswerInline(ctx context.Context, botID, queryID int64, results []tgpool.InlineResult, cacheTime int) error
	PrivateVideo(ctx context.Context, botID, userID int64, messageID int) (*media.File, error)
	PrivateLinks(ctx context.Context, botID, userID int64, messageID int) ([]string, error)
}

// Titles finds the name of a TMDB id.
type Titles interface {
	ByTMDB(ctx context.Context, tmdb int, series bool) (name string, year int, ok bool, err error)
}

// Service answers the people that write to the bots.
type Service struct {
	Bot Bot
	// Titles is nil when no Jellyfin is there to ask. Ids are then taken as they are.
	Titles Titles
	// Search looks up TMDB titles for inline search (@bot query). Nil disables inline search buttons.
	Search  Searcher
	Publish func(ctx context.Context, it Item) (file media.File, already bool, err error)
	// Allowed tells who may use the bots. Anybody else gets no answer.
	Allowed func(userID int64, username string) bool
	Log     *slog.Logger
	// Fetch opens one bot link and delivers every file to the person. Nil means links are refused.
	Fetch func(ctx context.Context, botID, userID int64, url string) ([]Fetched, error)
	// NewsWait is called when a person's link is queued, so news channels stop opening new links.
	NewsWait func()
	// NewsDone is called when that queued link has finished.
	NewsDone func()

	in    chan tgpool.Private
	jobs  chan job
	fetch chan fetchJob
	// waiting is the videos that still miss something, oldest first. wmu guards it, because the talk
	// loop and the link loop both add to it.
	waiting map[chat][]*draft
	wmu     *sync.Mutex
	queued  map[int64]int
	qmu     *sync.Mutex
}

// Fetched is one file the bot copied to the person.
type Fetched struct {
	MessageID int
	Video     *media.File
}

type chat struct{ bot, user int64 }

// draft is a video whose title is not settled yet.
type draft struct {
	messageID  int
	video      media.File
	ref        naming.Ref
	home       bool
	confirm    bool
	askEpisode bool
	title      string
	year       int
	// searchMessage is the bot's message that offers inline search for this video, 0 when none.
	searchMessage int
}

type job struct {
	chat chat
	item Item
}

type fetchJob struct {
	chat    chat
	replyTo int
	urls    []string
}

// New returns a service. Receive takes messages, Run answers them.
func New(s Service) *Service {
	s.in = make(chan tgpool.Private, backlog)
	s.jobs = make(chan job, backlog)
	s.fetch = make(chan fetchJob, backlog)
	s.waiting = map[chat][]*draft{}
	s.queued = map[int64]int{}
	s.qmu = &sync.Mutex{}
	s.wmu = &sync.Mutex{}
	return &s
}

// Receive takes a message from a bot and returns at once.
func (s *Service) Receive(m tgpool.Private) {
	select {
	case s.in <- m:
	default:
		s.Log.Warn("too many private messages, dropping one", "bot", m.BotID)
	}
}

// Run answers people until ctx ends. Videos are published one at a time beside the talk, so a slow
// file does not leave the next question without an answer.
func (s *Service) Run(ctx context.Context) {
	go s.work(ctx)
	go s.workFetch(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-s.in:
			if m.InlineQueryID != 0 {
				go func(m tgpool.Private) {
					qctx, cancel := context.WithTimeout(ctx, inlineTimeout)
					defer cancel()
					s.handleInline(qctx, m)
				}(m)
				continue
			}
			actx, cancel := context.WithTimeout(ctx, answerTimeout)
			s.handle(actx, m)
			cancel()
		}
	}
}

func (s *Service) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.jobs:
			s.publish(ctx, j)
		}
	}
}

func (s *Service) publish(ctx context.Context, j job) {
	pctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	file, already, err := s.Publish(pctx, j.item)
	if ctx.Err() != nil {
		return
	}
	text := addedText(j.item)
	switch {
	case err != nil:
		s.Log.Warn("cannot add a video sent to a bot", "tmdb", j.item.Ref.TMDB, "err", err)
		text = failedText(j.item, err)
	case already:
		text = alreadyText(j.item)
	default:
		s.Log.Info("added a video sent to a bot", "message", file.MessageID, "tmdb", j.item.Ref.TMDB, "path", file.RelPath)
	}
	s.say(ctx, j.chat, j.item.MessageID, text)
}

func (s *Service) handle(ctx context.Context, m tgpool.Private) {
	if s.Allowed == nil || !s.Allowed(m.UserID, m.Username) {
		s.Log.Debug("ignored a private message", "bot", m.BotID)
		return
	}
	c := chat{bot: m.BotID, user: m.UserID}
	switch {
	case m.InlineQueryID != 0:
		s.handleInline(ctx, m)
	case m.QueryID != 0:
		s.pressed(ctx, c, m)
	default:
		if m.Video != nil {
			s.received(ctx, c, m)
			return
		}
		if links := tguser.StartURLs(m.Text, m.URLs); len(links) > 0 {
			s.takeLinks(c, m.MessageID, links)
			return
		}
		s.told(ctx, c, m)
	}
}

// received starts a talk about a video. Its caption or its name may already say everything,
// unless its post also holds bot links: then the person says whether to open those instead.
func (s *Service) received(ctx context.Context, c chat, m tgpool.Private) {
	d := &draft{messageID: m.MessageID, video: *m.Video, ref: knownRef(m.Text, *m.Video)}
	s.keep(c, d)
	linked := len(tguser.StartURLs(m.Text, m.URLs)) > 0
	if linked || d.ref.TMDB == 0 {
		s.askType(ctx, c, d, linked)
		return
	}
	s.settle(ctx, c, d)
}

// knownRef is the title that the text sent with a video, or its file, already names.
func knownRef(text string, video media.File) naming.Ref {
	ref := naming.ParseRef(text)
	if ref.TMDB == 0 {
		ref.TMDB = naming.Parse(video.FileName, video.Caption).TMDBID
	}
	return ref
}

// told reads a text: a personal video name, an id, an episode, or a question for help.
func (s *Service) told(ctx context.Context, c chat, m tgpool.Private) {
	if strings.HasPrefix(m.Text, "/") {
		s.say(ctx, c, 0, helpText)
		return
	}
	inlineSel := isInlineSelection(m)
	if !inlineSel {
		if m.ReplyTo > 0 {
			if d := s.waitingHome(c, m.ReplyTo); d != nil {
				s.nameHome(ctx, c, d, m.Text)
				return
			}
			if d := s.waitingEpisode(c, m.ReplyTo); d != nil {
				s.answerEpisode(ctx, c, d, m.Text)
				return
			}
		} else {
			if homes := s.waitingHomes(c); len(homes) > 0 {
				if len(homes) > 1 {
					s.say(ctx, c, m.MessageID, severalHomeText)
					return
				}
				s.nameHome(ctx, c, homes[0], m.Text)
				return
			}
			if eps := s.waitingEpisodes(c); len(eps) == 1 {
				if season, episode, ok := naming.ParseSeasonEpisode(m.Text); ok {
					s.applyEpisode(ctx, c, eps[0], season, episode)
					return
				}
			}
		}
	}
	ref := naming.ParseRef(m.Text)
	if ref.TMDB == 0 && ref.Episode == 0 {
		if eps := s.waitingEpisodes(c); len(eps) == 1 {
			d := eps[0]
			s.say(ctx, c, d.messageID, askEpisodeText("📺 "+titleText(d.title, d.year, d.ref.TMDB)))
			return
		}
		s.say(ctx, c, m.MessageID, noRefText)
		return
	}
	if inlineSel && ref.TMDB > 0 {
		s.handleInlineSelection(ctx, c, m, ref)
		return
	}
	if m.ReplyTo > 0 {
		d, ok := s.recall(ctx, c, m.ReplyTo)
		if !ok {
			s.say(ctx, c, m.MessageID, goneText)
			return
		}
		s.name(ctx, c, d, ref)
		return
	}
	drafts, problem := s.meant(c, ref)
	if problem != "" {
		s.say(ctx, c, m.MessageID, problem)
		return
	}
	for _, d := range drafts {
		s.name(ctx, c, d, ref)
	}
}

// meant finds the waiting videos a loose text talks about. One series id names a whole batch, as
// long as every file says which episode it is.
func (s *Service) meant(c chat, ref naming.Ref) (drafts []*draft, problem string) {
	all := s.drafts(c)
	if len(all) == 0 {
		return nil, noVideoText
	}
	var open []*draft
	batch := !ref.Movie && ref.Episode == 0
	for _, d := range all {
		if (d.ref.TMDB == 0) == (ref.TMDB == 0) {
			continue
		}
		open = append(open, d)
	}
	if len(open) == 0 {
		open = all
	}
	for _, d := range open {
		batch = batch && naming.Parse(d.video.FileName, d.video.Caption).Episode
	}
	if len(open) > 1 && !batch {
		return nil, severalText
	}
	return open, ""
}

// name adds what a person wrote to a video. An episode alone leaves the title as it was.
func (s *Service) name(ctx context.Context, c chat, d *draft, ref naming.Ref) {
	if ref.TMDB == 0 {
		ref.TMDB = d.ref.TMDB
	}
	if ref.Episode == 0 && !ref.Movie && d.ref.Episode > 0 {
		ref.Season, ref.Episode, ref.Series = d.ref.Season, d.ref.Episode, true
	}
	d.ref = ref
	s.keep(c, d)
	if d.ref.TMDB == 0 {
		s.say(ctx, c, d.messageID, askIDText(d.video.FileName))
		return
	}
	s.settle(ctx, c, d)
}

// pressed reads the answer to "what is this video", "film or series", or the index button.
func (s *Service) pressed(ctx context.Context, c chat, m tgpool.Private) {
	if err := s.Bot.AnswerButton(ctx, m.BotID, m.QueryID); err != nil {
		s.Log.Debug("cannot answer a button", "err", err)
	}
	if messageID, ok := readConfirmButton(m.Button); ok {
		s.clearButtons(ctx, c, m.MessageID)
		d := s.waitingByID(c, messageID)
		if d == nil || d.ref.TMDB == 0 {
			s.say(ctx, c, 0, badButtonText)
			return
		}
		if d.ref.Series && d.ref.Episode == 0 {
			d.askEpisode = true
			s.keep(c, d)
			s.say(ctx, c, d.messageID, askEpisodeText("📺 "+titleText(d.title, d.year, d.ref.TMDB)))
			return
		}
		s.start(ctx, c, d, title{name: d.title, year: d.year, series: d.ref.Series})
		return
	}
	if messageID, ok := readChangeSEButton(m.Button); ok {
		s.clearButtons(ctx, c, m.MessageID)
		d := s.waitingByID(c, messageID)
		if d == nil || d.ref.TMDB == 0 {
			s.say(ctx, c, 0, badButtonText)
			return
		}
		d.askEpisode = true
		d.ref.Season, d.ref.Episode = 0, 0
		s.keep(c, d)
		s.say(ctx, c, d.messageID, askEpisodeText("📺 "+titleText(d.title, d.year, d.ref.TMDB)))
		return
	}
	if home, messageID, ok := readTypeButton(m.Button); ok {
		s.clearButtons(ctx, c, m.MessageID)
		d, found := s.recall(ctx, c, messageID)
		if !found {
			s.say(ctx, c, 0, goneText)
			return
		}
		d.home = home
		// A video read again after a restart has lost the title its caption or name says.
		if d.ref.TMDB == 0 {
			d.ref = knownRef(d.video.Caption, d.video)
		}
		s.keep(c, d)
		switch {
		case home:
			s.say(ctx, c, d.messageID, askHomeNameText(d.video.FileName))
		case d.ref.TMDB > 0:
			s.settle(ctx, c, d)
		default:
			s.say(ctx, c, d.messageID, askIDText(d.video.FileName))
		}
		return
	}
	if messageID, ok := readLinksButton(m.Button); ok {
		s.openInside(ctx, c, m.MessageID, messageID)
		return
	}
	if messageID, ok := readIndexButton(m.Button); ok {
		s.clearButtons(ctx, c, m.MessageID)
		d, found := s.recall(ctx, c, messageID)
		if !found {
			s.say(ctx, c, 0, goneText)
			return
		}
		s.keep(c, d)
		if d.ref.TMDB == 0 {
			d.ref.TMDB = naming.Parse(d.video.FileName, d.video.Caption).TMDBID
		}
		if d.ref.TMDB == 0 {
			s.say(ctx, c, d.messageID, askIDText(d.video.FileName))
			return
		}
		s.settle(ctx, c, d)
		return
	}
	series, messageID, tmdb, ok := readButton(m.Button)
	if !ok {
		s.say(ctx, c, 0, badButtonText)
		return
	}
	s.clearButtons(ctx, c, m.MessageID)
	d, ok := s.recall(ctx, c, messageID)
	if !ok {
		s.say(ctx, c, 0, goneText)
		return
	}
	d.ref.TMDB, d.ref.Movie, d.ref.Series = tmdb, !series, series
	s.keep(c, d)
	s.settle(ctx, c, d)
}

func (s *Service) waitingHome(c chat, messageID int) *draft {
	for _, d := range s.drafts(c) {
		if d.messageID == messageID && d.home {
			return d
		}
	}
	return nil
}

func (s *Service) waitingHomes(c chat) []*draft {
	var out []*draft
	for _, d := range s.drafts(c) {
		if d.home {
			out = append(out, d)
		}
	}
	return out
}

func (s *Service) waitingByID(c chat, messageID int) *draft {
	for _, d := range s.drafts(c) {
		if d.messageID == messageID {
			return d
		}
	}
	return nil
}

func (s *Service) waitingEpisode(c chat, messageID int) *draft {
	for _, d := range s.drafts(c) {
		if d.messageID == messageID && d.askEpisode {
			return d
		}
	}
	return nil
}

func (s *Service) waitingEpisodes(c chat) []*draft {
	var out []*draft
	for _, d := range s.drafts(c) {
		if d.askEpisode {
			out = append(out, d)
		}
	}
	return out
}

func (s *Service) answerEpisode(ctx context.Context, c chat, d *draft, text string) {
	season, episode, ok := naming.ParseSeasonEpisode(text)
	if !ok {
		s.say(ctx, c, d.messageID, askEpisodeText("📺 "+titleText(d.title, d.year, d.ref.TMDB)))
		return
	}
	s.applyEpisode(ctx, c, d, season, episode)
}

func (s *Service) applyEpisode(ctx context.Context, c chat, d *draft, season, episode int) {
	d.ref.Season, d.ref.Episode, d.ref.Series = season, episode, true
	d.askEpisode = false
	s.keep(c, d)
	if d.confirm {
		s.askConfirm(ctx, c, d)
		return
	}
	s.settle(ctx, c, d)
}

func (s *Service) handleInlineSelection(ctx context.Context, c chat, m tgpool.Private, ref naming.Ref) {
	var drafts []*draft
	if m.ReplyTo > 0 {
		d, ok := s.recall(ctx, c, m.ReplyTo)
		if !ok {
			s.say(ctx, c, m.MessageID, goneText)
			return
		}
		drafts = []*draft{d}
	} else {
		all := s.drafts(c)
		if len(all) == 0 {
			s.say(ctx, c, m.MessageID, noVideoText)
			return
		}
		if got, problem := s.meant(c, ref); problem == "" {
			drafts = got
		} else {
			// switch_inline_query_current_chat does not set ReplyTo, so fall back to the most recent waiting video.
			drafts = []*draft{all[len(all)-1]}
		}
	}
	name, year := parseInlineHeader(m.Text)
	if s.Titles != nil {
		if foundName, foundYear, ok, err := s.Titles.ByTMDB(ctx, ref.TMDB, ref.Series); err == nil && ok && foundName != "" {
			name, year = foundName, foundYear
		}
	}
	for _, d := range drafts {
		d.home = false
		d.confirm = true
		d.askEpisode = false
		s.clearButtons(ctx, c, d.searchMessage)
		d.searchMessage = 0
		d.title = name
		d.year = year
		d.ref = ref
		if ref.Series {
			parsed := naming.Parse(d.video.FileName, d.video.Caption)
			if parsed.Episode && parsed.Number > 0 {
				d.ref.Season, d.ref.Episode = parsed.Season, parsed.Number
				s.keep(c, d)
				s.askConfirm(ctx, c, d)
			} else {
				d.askEpisode = true
				s.keep(c, d)
				s.say(ctx, c, d.messageID, askEpisodeText("📺 "+titleText(d.title, d.year, d.ref.TMDB)))
			}
			continue
		}
		d.ref.Season, d.ref.Episode = 0, 0
		s.keep(c, d)
		s.askConfirm(ctx, c, d)
	}
}

func (s *Service) nameHome(ctx context.Context, c chat, d *draft, text string) {
	name := strings.TrimSpace(text)
	if name == "" {
		s.say(ctx, c, d.messageID, askHomeNameText(d.video.FileName))
		return
	}
	it := Item{BotID: c.bot, MessageID: d.messageID, Video: d.video, Title: name, Home: true}
	s.drop(c, d.messageID)
	s.say(ctx, c, d.messageID, workingText(it))
	select {
	case s.jobs <- job{chat: c, item: it}:
	case <-ctx.Done():
	}
}

// settle publishes a video when nothing is missing, and asks for the next missing thing otherwise.
func (s *Service) settle(ctx context.Context, c chat, d *draft) {
	parsed := naming.Parse(d.video.FileName, d.video.Caption)
	found, err := s.find(ctx, d.ref, parsed.Episode)
	if err != nil {
		s.say(ctx, c, d.messageID, lookupFailedText(err))
		return
	}
	if len(found) == 0 {
		s.say(ctx, c, d.messageID, unknownText(d.ref))
		d.ref = naming.Ref{}
		return
	}
	if len(found) > 1 {
		s.ask(ctx, c, d, found)
		return
	}
	title := found[0]
	d.ref.Movie, d.ref.Series = !title.series, title.series
	if title.series && d.ref.Episode == 0 {
		if !parsed.Episode || parsed.Number == 0 {
			s.say(ctx, c, d.messageID, askEpisodeText(titleText(title.name, title.year, d.ref.TMDB)))
			return
		}
		d.ref.Season, d.ref.Episode = parsed.Season, parsed.Number
	}
	if !title.series {
		d.ref.Season, d.ref.Episode = 0, 0
	}
	if title.name == "" {
		title.name, title.year = parsed.Title, parsed.Year
	}
	s.start(ctx, c, d, title)
}

func (s *Service) start(ctx context.Context, c chat, d *draft, t title) {
	it := Item{BotID: c.bot, MessageID: d.messageID, Video: d.video, Title: t.name, Year: t.year, Ref: d.ref}
	s.drop(c, d.messageID)
	s.say(ctx, c, d.messageID, workingText(it))
	select {
	case s.jobs <- job{chat: c, item: it}:
	case <-ctx.Done():
	}
}

type title struct {
	name   string
	year   int
	series bool
}

// find looks a TMDB id up. A bare number may be a film and a series. A file that says which
// episode it is is taken for the series.
func (s *Service) find(ctx context.Context, ref naming.Ref, episode bool) ([]title, error) {
	kinds := []bool{false, true}
	switch {
	case ref.Movie:
		kinds = []bool{false}
	case ref.Series:
		kinds = []bool{true}
	case episode:
		kinds = []bool{true, false}
	}
	var found []title
	for _, series := range kinds {
		t := title{series: series}
		if s.Titles != nil {
			var ok bool
			var err error
			if t.name, t.year, ok, err = s.Titles.ByTMDB(ctx, ref.TMDB, series); err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if series && episode {
			return []title{t}, nil
		}
		found = append(found, t)
	}
	return found, nil
}

// askType asks what a video is. linked adds the choice to open the bot links of its post.
func (s *Service) askType(ctx context.Context, c chat, d *draft, linked bool) {
	movieBtn := tgpool.Button{Text: typeMovieText, Data: writeTypeButton(false, d.messageID)}
	// A title that is already known needs no search: the press comes back and settles it.
	search := s.Search != nil && d.ref.TMDB == 0
	if search {
		movieBtn = tgpool.SwitchInlineButton(typeMovieText, guessQuery(d.video))
	}
	buttons := []tgpool.Button{
		movieBtn,
		{Text: typeHomeText, Data: writeTypeButton(true, d.messageID)},
	}
	if linked {
		buttons = append(buttons, tgpool.Button{Text: typeLinksText, Data: writeLinksButton(d.messageID)})
	}
	sent, err := s.Bot.SendPrivate(ctx, c.bot, c.user, d.messageID, askTypeText(d.video.FileName), buttons)
	if err != nil {
		s.Log.Warn("cannot answer a person", "bot", c.bot, "err", err)
	}
	if search {
		d.searchMessage = sent
	}
}

// openInside opens the bot links of a video's post instead of adding the video. The links are read
// again from the message, so the button also works after a restart.
func (s *Service) openInside(ctx context.Context, c chat, question, messageID int) {
	links, err := s.Bot.PrivateLinks(ctx, c.bot, c.user, messageID)
	if err != nil {
		s.Log.Warn("cannot read a private message", "bot", c.bot, "message", messageID, "err", err)
		s.say(ctx, c, 0, goneText)
		return
	}
	if len(links) == 0 {
		s.say(ctx, c, messageID, noLinkText)
		return
	}
	// A refused link leaves the question as it was, so it can be pressed again.
	if s.takeLinks(c, messageID, links) {
		s.drop(c, messageID)
		s.clearButtons(ctx, c, question)
	}
}

func (s *Service) clearButtons(ctx context.Context, c chat, messageID int) {
	if messageID <= 0 {
		return
	}
	if err := s.Bot.SetPrivateButtons(ctx, c.bot, c.user, messageID, nil); err != nil {
		s.Log.Warn("cannot clear buttons", "bot", c.bot, "message", messageID, "err", err)
	}
}

func (s *Service) ask(ctx context.Context, c chat, d *draft, found []title) {
	var buttons []tgpool.Button
	for _, t := range found {
		mark := "🎬 "
		if t.series {
			mark = "📺 "
		}
		buttons = append(buttons, tgpool.Button{
			Text: mark + titleText(t.name, t.year, d.ref.TMDB),
			Data: writeButton(t.series, d.messageID, d.ref.TMDB),
		})
	}
	if _, err := s.Bot.SendPrivate(ctx, c.bot, c.user, d.messageID, askKindText(d.ref.TMDB), buttons); err != nil {
		s.Log.Warn("cannot answer a person", "bot", c.bot, "err", err)
	}
}

func (s *Service) say(ctx context.Context, c chat, replyTo int, text string) {
	if _, err := s.Bot.SendPrivate(ctx, c.bot, c.user, replyTo, text, nil); err != nil {
		s.Log.Warn("cannot answer a person", "bot", c.bot, "err", err)
	}
}

// drafts is a copy of the videos of a chat that still wait.
func (s *Service) drafts(c chat) []*draft {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return slices.Clone(s.waiting[c])
}

// keep puts a video on the waiting list, once.
func (s *Service) keep(c chat, d *draft) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	list := append(without(s.waiting[c], d.messageID), d)
	if len(list) > waitingLimit {
		list = list[len(list)-waitingLimit:]
	}
	s.waiting[c] = list
}

func (s *Service) drop(c chat, messageID int) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	rest := without(s.waiting[c], messageID)
	if len(rest) == 0 {
		delete(s.waiting, c)
		return
	}
	s.waiting[c] = rest
}

// without is the list without the video of a message, as a new slice.
func without(list []*draft, messageID int) []*draft {
	var rest []*draft
	for _, d := range list {
		if d.messageID != messageID {
			rest = append(rest, d)
		}
	}
	return rest
}

// recall finds the video of a message, also after a restart or after it was published.
func (s *Service) recall(ctx context.Context, c chat, messageID int) (*draft, bool) {
	for _, d := range s.drafts(c) {
		if d.messageID == messageID {
			return d, true
		}
	}
	video, err := s.Bot.PrivateVideo(ctx, c.bot, c.user, messageID)
	if err != nil {
		s.Log.Warn("cannot read a private message", "bot", c.bot, "message", messageID, "err", err)
		return nil, false
	}
	if video == nil {
		return nil, false
	}
	for _, d := range s.drafts(c) {
		if d.messageID == video.MessageID {
			return d, true
		}
	}
	return &draft{messageID: video.MessageID, video: *video}, true
}

func writeButton(series bool, messageID, tmdb int) string {
	kind := "m"
	if series {
		kind = "s"
	}
	return strings.Join([]string{kind, strconv.Itoa(messageID), strconv.Itoa(tmdb)}, ":")
}

func readButton(data string) (series bool, messageID, tmdb int, ok bool) {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || (parts[0] != "m" && parts[0] != "s") {
		return false, 0, 0, false
	}
	messageID, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, 0, 0, false
	}
	tmdb, err = strconv.Atoi(parts[2])
	return parts[0] == "s", messageID, tmdb, err == nil && tmdb > 0 && messageID > 0
}

// IndexButton is the glass button under a video that arrived through a bot link.
func IndexButton(messageID int) tgpool.Button {
	return tgpool.Button{Text: indexYesText, Data: "ix:" + strconv.Itoa(messageID)}
}

func writeTypeButton(home bool, messageID int) string {
	kind := "m"
	if home {
		kind = "h"
	}
	return "ty:" + kind + ":" + strconv.Itoa(messageID)
}

func readTypeButton(data string) (home bool, messageID int, ok bool) {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != "ty" || (parts[1] != "m" && parts[1] != "h") {
		return false, 0, false
	}
	n, err := strconv.Atoi(parts[2])
	return parts[1] == "h", n, err == nil && n > 0
}

func readIndexButton(data string) (int, bool) { return readMessageButton("ix:", data) }

func writeLinksButton(messageID int) string { return "ln:" + strconv.Itoa(messageID) }

func readLinksButton(data string) (int, bool) { return readMessageButton("ln:", data) }

// readMessageButton reads button data that is a prefix and a message id.
func readMessageButton(prefix, data string) (int, bool) {
	id, ok := strings.CutPrefix(data, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(id)
	return n, err == nil && n > 0
}

// takeLinks queues bot links and reports whether it took them.
func (s *Service) takeLinks(c chat, replyTo int, urls []string) bool {
	if s.Fetch == nil {
		s.say(context.Background(), c, replyTo, noAccountText)
		return false
	}
	s.qmu.Lock()
	if s.queued[c.user] >= fetchWaitLimit {
		s.qmu.Unlock()
		s.say(context.Background(), c, replyTo, fetchBusyText)
		return false
	}
	s.queued[c.user]++
	s.qmu.Unlock()
	if s.NewsWait != nil {
		s.NewsWait()
	}
	s.say(context.Background(), c, replyTo, fetchWaitText)
	select {
	case s.fetch <- fetchJob{chat: c, replyTo: replyTo, urls: urls}:
		return true
	default:
		s.qmu.Lock()
		s.queued[c.user]--
		s.qmu.Unlock()
		if s.NewsDone != nil {
			s.NewsDone()
		}
		s.say(context.Background(), c, replyTo, fetchBusyText)
		return false
	}
}

func (s *Service) workFetch(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.fetch:
			s.runFetch(ctx, j)
			if s.NewsDone != nil {
				s.NewsDone()
			}
			s.qmu.Lock()
			s.queued[j.chat.user]--
			if s.queued[j.chat.user] <= 0 {
				delete(s.queued, j.chat.user)
			}
			s.qmu.Unlock()
		}
	}
}

func (s *Service) runFetch(ctx context.Context, j fetchJob) {
	fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	var failed []string
	got := 0
	for _, url := range j.urls {
		files, err := s.Fetch(fctx, j.chat.bot, j.chat.user, url)
		if err != nil {
			s.Log.Warn("cannot open a bot link", "url", url, "err", err)
			failed = append(failed, err.Error())
			continue
		}
		for _, file := range files {
			if file.Video != nil {
				s.keep(j.chat, &draft{messageID: file.MessageID, video: *file.Video})
			}
		}
		got += len(files)
	}
	switch {
	case got == 0 && len(failed) > 0:
		s.say(ctx, j.chat, j.replyTo, "Could not open that link.\n"+strings.Join(failed, "\n"))
	case got == 0:
		s.say(ctx, j.chat, j.replyTo, "The bot finished without a file.")
	case len(failed) > 0:
		s.say(ctx, j.chat, j.replyTo, "Some links failed.\n"+strings.Join(failed, "\n"))
	}
}
