package botinbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tgpool"
)

const (
	botID  = 7
	person = 42
)

type sent struct {
	replyTo int
	text    string
	buttons []tgpool.Button
}

// sentID is the id the fake gives to the n-th message it sends.
func sentID(n int) int { return 1000 + n }

type fakeBot struct {
	sent     []sent
	cleared  []int
	videos   map[int]*media.File
	links    map[int][]string
	pushed   int
	inlined  [][]tgpool.InlineResult
	inlineID int64
}

func (b *fakeBot) SendPrivate(_ context.Context, _, _ int64, replyTo int, text string, buttons []tgpool.Button) (int, error) {
	b.sent = append(b.sent, sent{replyTo, text, buttons})
	return sentID(len(b.sent)), nil
}

func (b *fakeBot) SetPrivateButtons(_ context.Context, _, _ int64, messageID int, buttons []tgpool.Button) error {
	if len(buttons) == 0 {
		b.cleared = append(b.cleared, messageID)
	}
	return nil
}

func (b *fakeBot) AnswerButton(context.Context, int64, int64) error { b.pushed++; return nil }

func (b *fakeBot) AnswerInline(_ context.Context, _ int64, queryID int64, results []tgpool.InlineResult, _ int) error {
	b.inlineID = queryID
	b.inlined = append(b.inlined, results)
	return nil
}

func (b *fakeBot) PrivateVideo(_ context.Context, _ int64, id int) (*media.File, error) {
	return b.videos[id], nil
}

func (b *fakeBot) PrivateLinks(_ context.Context, _, _ int64, id int) ([]string, error) {
	return b.links[id], nil
}

func (b *fakeBot) last() sent {
	if len(b.sent) == 0 {
		return sent{}
	}
	return b.sent[len(b.sent)-1]
}

type fakeTitles map[string]string

func (f fakeTitles) ByTMDB(_ context.Context, id int, series bool) (string, int, bool, error) {
	name, ok := f[writeButton(series, 1, id)]
	if name == "down" {
		return "", 0, false, errors.New("jellyfin is down")
	}
	return name, 2000, ok, nil
}

type talk struct {
	t   *testing.T
	s   *Service
	bot *fakeBot
}

func newTalk(t *testing.T) *talk {
	bot := &fakeBot{videos: map[int]*media.File{}, links: map[int][]string{}}
	s := New(Service{
		Bot: bot,
		Titles: fakeTitles{
			"m:1:603": "The Matrix", "s:1:1399": "Thrones", "m:1:10": "Ten", "s:1:10": "Ten Show", "m:1:500": "down",
		},
		Allowed: func(id int64, _ string) bool { return id == person },
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return &talk{t: t, s: s, bot: bot}
}

func (k *talk) video(id int, name, caption string) {
	k.t.Helper()
	f := &media.File{MessageID: id, DocID: int64(id) * 100, FileName: name, Caption: caption, Size: 5}
	k.bot.videos[id] = f
	k.s.handle(k.t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: id, Text: caption, Video: f})
}

func (k *talk) text(replyTo int, text string) {
	k.t.Helper()
	k.s.handle(k.t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: 900, ReplyTo: replyTo, Text: text})
}

func (k *talk) queued() []Item {
	var out []Item
	for {
		select {
		case j := <-k.s.jobs:
			out = append(out, j.item)
		default:
			return out
		}
	}
}

func (k *talk) wantOne(messageID int, title string, ref naming.Ref) {
	k.t.Helper()
	got := k.queued()
	if len(got) != 1 || got[0].MessageID != messageID || got[0].Title != title || got[0].Ref != ref {
		k.t.Fatalf("queued %+v, want message %d %q %+v; last answer %q", got, messageID, title, ref, k.bot.last().text)
	}
}

func TestAVideoThenAnID(t *testing.T) {
	k := newTalk(t)
	k.video(1, "random_name.mkv", "")
	got := k.bot.last()
	if got.replyTo != 1 || len(got.buttons) != 2 || got.buttons[0].Text != typeMovieText || got.buttons[1].Text != typeHomeText {
		t.Fatalf("asked type %+v", got)
	}
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: 55, QueryID: 3, Button: got.buttons[0].Data})
	if k.bot.pushed != 1 || len(k.bot.cleared) != 1 || k.bot.cleared[0] != 55 {
		t.Fatalf("callback not acknowledged/cleared: pushed=%d cleared=%v", k.bot.pushed, k.bot.cleared)
	}
	if asked := k.bot.last(); asked.replyTo != 1 || !strings.Contains(asked.text, "TMDB id") {
		t.Fatalf("asked %+v", asked)
	}
	k.text(0, "603")
	k.wantOne(1, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
	if len(k.s.waiting) != 0 {
		t.Errorf("the video still waits")
	}
}

func TestPersonalVideoFlow(t *testing.T) {
	k := newTalk(t)
	k.video(1, "VID_20261223.mp4", "")
	got := k.bot.last()
	if got.replyTo != 1 || len(got.buttons) != 2 || got.buttons[1].Text != typeHomeText {
		t.Fatalf("asked type %+v", got)
	}
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: 77, QueryID: 4, Button: got.buttons[1].Data})
	if k.bot.pushed != 1 || len(k.bot.cleared) != 1 || k.bot.cleared[0] != 77 {
		t.Fatalf("callback not acknowledged/cleared: pushed=%d cleared=%v", k.bot.pushed, k.bot.cleared)
	}
	if asked := k.bot.last(); asked.replyTo != 1 || !strings.Contains(asked.text, "name") || strings.Contains(asked.text, "TMDB") {
		t.Fatalf("asked home name %+v", asked)
	}
	k.text(0, "Summer Trip 2025")
	queued := k.queued()
	if len(queued) != 1 || queued[0].MessageID != 1 || !queued[0].Home || queued[0].Title != "Summer Trip 2025" || queued[0].Ref != (naming.Ref{}) {
		t.Fatalf("queued %+v", queued)
	}
	if len(k.s.waiting) != 0 {
		t.Errorf("the personal video still waits")
	}
}

func TestSeveralPersonalVideosNeedReply(t *testing.T) {
	k := newTalk(t)
	k.video(1, "a.mp4", "")
	b1 := k.bot.last().buttons[1].Data
	k.video(2, "b.mp4", "")
	b2 := k.bot.last().buttons[1].Data
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: 81, QueryID: 10, Button: b1})
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: 82, QueryID: 11, Button: b2})
	k.text(0, "Clip")
	if len(k.queued()) != 0 || k.bot.last().text != severalHomeText {
		t.Fatalf("answered %q", k.bot.last().text)
	}
	k.text(2, "Birthday")
	queued := k.queued()
	if len(queued) != 1 || queued[0].MessageID != 2 || !queued[0].Home || queued[0].Title != "Birthday" {
		t.Fatalf("queued %+v", queued)
	}
}

func TestTheCaptionMayNameTheTitle(t *testing.T) {
	k := newTalk(t)
	k.video(1, "a.mkv", "watch this https://www.themoviedb.org/movie/603")
	k.wantOne(1, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}

func TestANumberThatIsAFilmAndASeriesIsAskedAbout(t *testing.T) {
	k := newTalk(t)
	k.video(1, "a.mkv", "10")
	buttons := k.bot.last().buttons
	if len(buttons) != 2 || len(k.queued()) != 0 {
		t.Fatalf("buttons %+v", buttons)
	}
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, QueryID: 5, Button: buttons[1].Data})
	if !strings.Contains(k.bot.last().text, "Which episode") || k.bot.pushed != 1 {
		t.Fatalf("answered %+v", k.bot.last())
	}
	k.text(0, "S02E03")
	k.wantOne(1, "Ten Show", naming.Ref{TMDB: 10, Series: true, Season: 2, Episode: 3})
}

func TestOneSeriesIDNamesAWholeBatch(t *testing.T) {
	k := newTalk(t)
	k.video(1, "Show.S01E01.mkv", "")
	k.video(2, "Show.S01E02.mkv", "")
	k.text(0, "1399")
	got := k.queued()
	if len(got) != 2 || got[0].Ref.Episode != 1 || got[1].Ref.Episode != 2 || got[1].Title != "Thrones" {
		t.Fatalf("queued %+v", got)
	}
}

func TestSeveralFilmsNeedAnAnswerToTheVideo(t *testing.T) {
	k := newTalk(t)
	k.video(1, "a.mkv", "")
	k.video(2, "b.mkv", "")
	k.text(0, "603")
	if len(k.queued()) != 0 || k.bot.last().text != severalText {
		t.Fatalf("answered %q", k.bot.last().text)
	}
	k.text(2, "603")
	k.wantOne(2, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}

func TestAnAnswerCorrectsAFinishedVideo(t *testing.T) {
	k := newTalk(t)
	k.video(1, "a.mkv", "603")
	k.queued()
	k.text(1, "tv 1399 S01E05")
	k.wantOne(1, "Thrones", naming.Ref{TMDB: 1399, Series: true, Season: 1, Episode: 5})
}

func TestWrongIDsAndFailuresAreSaid(t *testing.T) {
	k := newTalk(t)
	k.text(0, "603")
	if k.bot.last().text != noVideoText {
		t.Errorf("no video: %q", k.bot.last().text)
	}
	k.video(1, "a.mkv", "")
	for text, want := range map[string]string{
		"77": "TMDB has no", "movie 500": "jellyfin is down", "hello": noRefText, "/start": helpText,
	} {
		k.text(0, text)
		if got := k.bot.last().text; !strings.Contains(got, want) {
			t.Errorf("%q answered %q, want %q", text, got, want)
		}
	}
	k.text(0, "603")
	k.wantOne(1, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}

func TestStrangersGetNoAnswer(t *testing.T) {
	k := newTalk(t)
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: 1, MessageID: 1, Text: "/start"})
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: 1, MessageID: 2, Text: "603", Video: &media.File{DocID: 1}})
	if len(k.bot.sent) != 0 || len(k.queued()) != 0 {
		t.Fatalf("a stranger was answered: %+v", k.bot.sent)
	}
}

func TestTheResultIsTold(t *testing.T) {
	k := newTalk(t)
	it := Item{MessageID: 1, Title: "The Matrix", Year: 1999, Ref: naming.Ref{TMDB: 603, Movie: true}}
	for _, c := range []struct {
		already bool
		err     error
		want    string
	}{{false, nil, "✅ In the library: The Matrix (1999)"}, {true, nil, "Already"}, {false, errors.New("no rights"), "no rights"}} {
		k.s.Publish = func(context.Context, Item) (media.File, bool, error) { return media.File{}, c.already, c.err }
		k.s.publish(t.Context(), job{chat: chat{botID, person}, item: it})
		if got := k.bot.last(); got.replyTo != 1 || !strings.Contains(got.text, c.want) {
			t.Errorf("told %+v, want %q", got, c.want)
		}
	}
}

func TestALinkIsOpenedAndAVideoAsksToIndex(t *testing.T) {
	k := newTalk(t)
	video := &media.File{MessageID: 5, DocID: 50, FileName: "Heat.1995.mkv", Size: 5}
	k.bot.videos[5] = video
	k.s.Fetch = func(_ context.Context, _, _ int64, url string) ([]Fetched, error) {
		if url != "https://t.me/news_movie17_bot?start=abc" {
			t.Fatalf("url %s", url)
		}
		return []Fetched{{MessageID: 5, Video: video}}, nil
	}
	done := make(chan struct{})
	inner := k.s.Fetch
	k.s.Fetch = func(ctx context.Context, botID, userID int64, url string) ([]Fetched, error) {
		files, err := inner(ctx, botID, userID, url)
		close(done)
		return files, err
	}
	go k.s.workFetch(t.Context())
	k.s.handle(t.Context(), tgpool.Private{
		BotID: botID, UserID: person, MessageID: 1,
		Text: "https://t.me/news_movie17_bot?start=abc",
	})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("link was not opened")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(k.bot.sent[0].text, "Opening") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(k.bot.sent) == 0 || !strings.Contains(k.bot.sent[0].text, "Opening") {
		t.Fatalf("no wait line: %+v", k.bot.sent)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := k.s.waiting[chat{botID, person}]; ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	k.s.handle(t.Context(), tgpool.Private{BotID: botID, UserID: person, QueryID: 9, MessageID: 5, Button: "ix:5"})
	if !strings.Contains(k.bot.last().text, "TMDB") {
		t.Fatalf("index ask: %+v", k.bot.last())
	}
	k.text(5, "603")
	k.wantOne(5, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}

func TestAForwardedButtonLinkIsOpened(t *testing.T) {
	k := newTalk(t)
	opened := ""
	k.s.Fetch = func(_ context.Context, _, _ int64, url string) ([]Fetched, error) {
		opened = url
		return []Fetched{{MessageID: 8}}, nil
	}
	go k.s.workFetch(t.Context())
	k.s.handle(t.Context(), tgpool.Private{
		BotID: botID, UserID: person, MessageID: 2, Text: "download",
		URLs: []string{"https://t.me/FileBot?start=zz"},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && opened == "" {
		time.Sleep(10 * time.Millisecond)
	}
	if opened != "https://t.me/filebot?start=zz" {
		t.Fatalf("opened %q", opened)
	}
}

const insideLink = "https://t.me/filebot?start=zz"

// linkedVideo sends a video whose post holds a bot link behind a word of its caption.
func (k *talk) linkedVideo(id int, name, caption string) {
	k.t.Helper()
	f := &media.File{MessageID: id, DocID: int64(id) * 100, FileName: name, Caption: caption, Size: 5}
	k.bot.videos[id] = f
	k.bot.links[id] = []string{insideLink}
	k.s.Fetch = func(context.Context, int64, int64, string) ([]Fetched, error) { return nil, nil }
	k.s.handle(k.t.Context(), tgpool.Private{
		BotID: botID, UserID: person, MessageID: id, Text: caption, Video: f, URLs: k.bot.links[id],
	})
}

func (k *talk) press(question int, data string) {
	k.t.Helper()
	k.s.handle(k.t.Context(), tgpool.Private{BotID: botID, UserID: person, MessageID: question, QueryID: 1, Button: data})
}

func (k *talk) fetches() []fetchJob {
	var out []fetchJob
	for {
		select {
		case j := <-k.s.fetch:
			out = append(out, j)
		default:
			return out
		}
	}
}

func (k *talk) wantFetch(replyTo int) {
	k.t.Helper()
	got := k.fetches()
	if len(got) != 1 || got[0].replyTo != replyTo || len(got[0].urls) != 1 || got[0].urls[0] != insideLink {
		k.t.Fatalf("fetches %+v, want the link of message %d; last answer %q", got, replyTo, k.bot.last().text)
	}
}

func TestAVideoWithALinkAsksThreeThings(t *testing.T) {
	k := newTalk(t)
	k.linkedVideo(1, "a.mkv", "download")
	got := k.bot.last()
	if len(got.buttons) != 3 || got.buttons[0].Text != typeMovieText || got.buttons[1].Text != typeHomeText || got.buttons[2].Text != typeLinksText {
		t.Fatalf("asked %+v", got)
	}
	if len(k.fetches()) != 0 {
		t.Fatal("the link was opened without asking")
	}
	k.press(55, got.buttons[2].Data)
	k.wantFetch(1)
	if len(k.s.waiting) != 0 || len(k.bot.cleared) != 1 || k.bot.cleared[0] != 55 {
		t.Fatalf("waiting %v cleared %v", k.s.waiting, k.bot.cleared)
	}
}

func TestTheLinkButtonWorksAfterARestart(t *testing.T) {
	k := newTalk(t)
	k.linkedVideo(1, "a.mkv", "download")
	data := k.bot.last().buttons[2].Data
	clear(k.s.waiting)
	k.press(55, data)
	k.wantFetch(1)
}

func TestABusyLinkKeepsTheQuestion(t *testing.T) {
	k := newTalk(t)
	k.linkedVideo(1, "a.mkv", "download")
	k.s.queued[person] = fetchWaitLimit
	k.press(55, k.bot.last().buttons[2].Data)
	if k.bot.last().text != fetchBusyText || len(k.fetches()) != 0 || len(k.bot.cleared) != 0 || k.s.waitingByID(chat{botID, person}, 1) == nil {
		t.Fatalf("answered %q, cleared %v", k.bot.last().text, k.bot.cleared)
	}
}

func TestAKnownTitleWithALinkIsStillAskedAbout(t *testing.T) {
	k := newTalk(t)
	k.s.Search = &fakeSearcher{}
	k.linkedVideo(1, "a.mkv", "603")
	got := k.bot.last()
	if len(got.buttons) != 3 || got.buttons[0].SwitchInline != nil || len(k.queued()) != 0 {
		t.Fatalf("asked %+v", got)
	}
	k.press(55, got.buttons[0].Data)
	k.wantOne(1, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}

func TestAnUnknownTitleWithALinkOffersSearch(t *testing.T) {
	k := newTalk(t)
	k.s.Search = &fakeSearcher{}
	k.linkedVideo(1, "Heat.1995.mkv", "")
	got := k.bot.last()
	if len(got.buttons) != 3 || got.buttons[0].SwitchInline == nil || got.buttons[2].Text != typeLinksText {
		t.Fatalf("asked %+v", got)
	}
}

func TestAKnownTitleSurvivesARestart(t *testing.T) {
	k := newTalk(t)
	k.linkedVideo(1, "a.mkv", "603")
	data := k.bot.last().buttons[0].Data
	clear(k.s.waiting)
	k.press(55, data)
	k.wantOne(1, "The Matrix", naming.Ref{TMDB: 603, Movie: true})
}
