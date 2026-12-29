package subindex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/hashindex"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tguser"
)

func TestTagRoundTrip(t *testing.T) {
	for _, key := range []Key{
		{TMDB: 603, Language: "fa", Size: 1234},
		{TMDB: 1396, Season: 2, Episode: 10, Language: "fil", Machine: true, Size: 0},
		{TMDB: 1396, Season: 0, Episode: 3, Language: "de", Size: 9}, // a special
	} {
		if got, ok := ParseTag("💬 Title\n" + key.Tag()); !ok || got != key {
			t.Errorf("%s: got %+v", key.Tag(), got)
		}
	}
	for _, bad := range []Key{
		{Language: "fa"},
		{TMDB: 1, Language: "Persian"},
		{TMDB: 1, Season: 1, Language: "fa"},
	} {
		if bad.Tag() != "" {
			t.Errorf("%+v got a tag", bad)
		}
	}
	if _, ok := ParseTag("#tm_m_603_fa"); ok {
		t.Error("a video tag was read as a subtitle")
	}
}

type sent struct{ name, caption string }

type fakeSender struct{ posts []sent }

func (f *fakeSender) SendDocumentIn(_ context.Context, _ int64, name, caption string, _ []byte) (int, error) {
	f.posts = append(f.posts, sent{name, caption})
	return 100 + len(f.posts), nil
}

func openCatalog(t *testing.T, path string) *catalog.Catalog {
	t.Helper()
	cat, err := catalog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	return cat
}

func poster(cat *catalog.Catalog, send Sender) *Poster {
	return &Poster{
		Channel: func(context.Context) (Channel, bool) { return Channel{ID: 1, Username: "subs"}, true },
		Send:    send, Catalog: cat, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestAResultIsPostedOnceAndQueuedForTheIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "c.db")
	cat := openCatalog(t, path)
	send := &fakeSender{}
	m := subtitles.Meta{TMDB: 603, Title: "The Matrix", Size: 9}
	found := subtitles.Result{Language: "fa", Outcome: subtitles.OutcomeOnline, Format: "srt", Text: "text"}

	p := poster(cat, send)
	p.Result(ctx, m, found)
	p.Result(ctx, m, found)
	p.Result(ctx, m, subtitles.Result{Language: "de", Outcome: subtitles.OutcomeTelegram, Format: "srt", Text: "other"})
	p.Result(ctx, subtitles.Meta{Title: "Unknown"}, found)
	// A restart must not post it again.
	poster(openCatalog(t, path), send).Result(ctx, m, found)

	if len(send.posts) != 1 || !strings.HasSuffix(send.posts[0].caption, "#sub_tm_m_603_fa_s9") {
		t.Fatalf("posted %+v", send.posts)
	}
	queue, err := cat.UnsharedMirrorPosts(ctx, 10)
	if err != nil || len(queue) != 1 || queue[0].DestID != 101 || queue[0].Username != "subs" || queue[0].Caption != "#sub_tm_m_603_fa_s9" {
		t.Fatalf("queue %+v, %v", queue, err)
	}
	if err := cat.MarkShared(ctx, queue[0].MirrorID, queue[0].MessageID); err != nil {
		t.Fatal(err)
	}
	if queue, err = cat.UnsharedMirrorPosts(ctx, 10); err != nil || len(queue) != 0 {
		t.Fatalf("still queued: %+v, %v", queue, err)
	}
}

// fakeIndex answers one page. A pattern that ends in * matches every tag that starts with it, and
// any other only its own tag, as hashindex.Client.Query documents.
type fakeIndex struct {
	entries []hashindex.Entry
	err     error
	asked   int
}

func (f *fakeIndex) Query(_ context.Context, pattern string) ([]hashindex.Entry, error) {
	f.asked++
	var out []hashindex.Entry
	prefix, wild := strings.CutSuffix(pattern, "*")
	for _, e := range f.entries {
		if (e.Tag == pattern || wild && strings.HasPrefix(e.Tag, prefix)) && len(out) < pageSize {
			out = append(out, e)
		}
	}
	return out, f.err
}

type fakePosts struct {
	captions  map[int]string
	files     map[int]string
	opened    []int
	signedOut bool
	busy      int // how many times the account is busy before it answers
}

func (f *fakePosts) HasAccount() bool { return !f.signedOut }

func (f *fakePosts) PostsByLink(_ context.Context, refs []tguser.PostRef) ([]tguser.SearchHit, error) {
	if f.busy > 0 {
		f.busy--
		return nil, tguser.ErrNoFreeSession
	}
	var hits []tguser.SearchHit
	for _, ref := range refs {
		hits = append(hits, tguser.SearchHit{MessageID: ref.Message, Name: "a.srt", Caption: f.captions[ref.Message]})
	}
	return hits, nil
}

func (f *fakePosts) DownloadMessage(_ context.Context, _ tguser.SourceRef, id int, _ int64) (string, []byte, error) {
	f.opened = append(f.opened, id)
	return "a.srt", []byte(f.files[id]), nil
}

func german() string {
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, "%d\n00:%02d:00,000 --> 00:%02d:02,000\nIch bin nicht hier und das ist gut für die Leute, aber wir haben auch noch etwas.\n\n", i+1, i+50, i+50)
	}
	return b.String()
}

func TestLookupTakesTheSameFileFirstAndRefusesWhatDoesNotFit(t *testing.T) {
	index := &fakeIndex{}
	posts := &fakePosts{captions: map[int]string{}, files: map[int]string{}}
	add := func(id int, tag, text string) {
		index.entries = append(index.entries, hashindex.Entry{Channel: "subs", Message: id, Tag: tag})
		posts.captions[id], posts.files[id] = tag, text
	}
	add(1, "#sub_tm_m_603_de_s5", german())
	add(2, "#sub_tm_m_603_de_s9", "1\n00:00:01,000 --> 00:00:02,000\nno\n")
	add(3, "#sub_tm_m_603_de_mt_s9", german())
	add(4, "#sub_tm_m_603_de_s9", german())
	add(5, "#sub_tm_m_6030_de_s9", german())
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m := subtitles.Meta{TMDB: 603, Size: 9, Quality: "1080p"}

	got := source.Lookup(context.Background(), m, "de", false, 90*60)
	if got == nil || got.Machine || fmt.Sprint(posts.opened) != "[2 4]" {
		t.Fatalf("got %+v after opening %v", got, posts.opened)
	}
	if got = source.Lookup(context.Background(), m, "de", true, 90*60); got == nil || !got.Machine || index.asked != 1 {
		t.Fatalf("machine: got %+v after %d queries", got, index.asked)
	}
}

func TestLookupFindsTheSameFileBeyondTheFirstPage(t *testing.T) {
	index := &fakeIndex{}
	for i := range pageSize {
		index.entries = append(index.entries, hashindex.Entry{Channel: "other", Message: 100 + i, Tag: "#sub_tm_m_603_de_s5"})
	}
	index.entries = append(index.entries, hashindex.Entry{Channel: "subs", Message: 1, Tag: "#sub_tm_m_603_de_s9"})
	posts := &fakePosts{captions: map[int]string{1: "#sub_tm_m_603_de_s9"}, files: map[int]string{1: german()}}
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	if got := source.Lookup(context.Background(), subtitles.Meta{TMDB: 603, Size: 9}, "de", false, 90*60); got == nil {
		t.Fatalf("not found after opening %v", posts.opened)
	}
}

func TestLookupAsksNothingUntilAnAccountIsSignedIn(t *testing.T) {
	index := &fakeIndex{}
	posts := &fakePosts{signedOut: true}
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m := subtitles.Meta{TMDB: 603}
	source.Lookup(context.Background(), m, "de", false, 0)
	if index.asked != 0 {
		t.Fatalf("asked %d times without an account", index.asked)
	}
	posts.signedOut = false
	source.Lookup(context.Background(), m, "de", false, 0)
	if index.asked != 1 {
		t.Errorf("asked %d times after signing in", index.asked)
	}
}

// onceIndex answers one question and fails after that.
type onceIndex struct{ fakeIndex }

func (f *onceIndex) Query(ctx context.Context, pattern string) ([]hashindex.Entry, error) {
	if f.asked > 0 {
		f.err = errors.New("no answer")
	}
	return f.fakeIndex.Query(ctx, pattern)
}

func TestLookupKeepsWhatItGotWhenAFurtherQuestionFails(t *testing.T) {
	index := &onceIndex{}
	for i := range pageSize {
		index.entries = append(index.entries, hashindex.Entry{Channel: "subs", Message: i + 1, Tag: "#sub_tm_m_603_de_s9"})
	}
	posts := &fakePosts{captions: map[int]string{1: "#sub_tm_m_603_de_s9"}, files: map[int]string{1: german()}}
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	got := source.Lookup(context.Background(), subtitles.Meta{TMDB: 603, Size: 9}, "de", false, 90*60)
	if got == nil || index.asked != 2 {
		t.Fatalf("got %+v after %d queries", got, index.asked)
	}
}

// stuckPosts never answers, like an account Telegram told to wait.
type stuckPosts struct {
	fakePosts
	asked int
}

func (f *stuckPosts) PostsByLink(ctx context.Context, _ []tguser.PostRef) ([]tguser.SearchHit, error) {
	f.asked++
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestLookupDoesNotWaitForEverOnAPost(t *testing.T) {
	index := &fakeIndex{entries: []hashindex.Entry{{Channel: "subs", Message: 1, Tag: "#sub_tm_m_603_de_s9"}}}
	posts := &stuckPosts{}
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), OpenFor: time.Millisecond}
	m := subtitles.Meta{TMDB: 603, Size: 9}
	source.Lookup(context.Background(), m, "de", false, 0)
	source.Lookup(context.Background(), m, "de", false, 0)
	source.Lookup(context.Background(), m, "fa", false, 0)
	if posts.asked != 1 || index.asked != 1 {
		t.Errorf("opened %d times, asked %d times", posts.asked, index.asked)
	}
}

func TestLookupLeavesAFailingIndexAlone(t *testing.T) {
	index := &fakeIndex{err: errors.New("no answer")}
	now := time.Unix(0, 0)
	source := &Source{
		Index: index, Posts: &fakePosts{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return now },
	}
	m := subtitles.Meta{TMDB: 1}
	source.Lookup(context.Background(), m, "de", false, 0)
	source.Lookup(context.Background(), m, "fa", false, 0)
	now = now.Add(pause)
	source.Lookup(context.Background(), m, "de", false, 0)
	if index.asked != 2 {
		t.Errorf("asked %d times", index.asked)
	}
}

// The index matches a pattern with * against the whole tag, as path.Match does.
func TestAPatternCoversItsSubtitleOnly(t *testing.T) {
	for _, c := range []struct {
		key     Key
		yes, no []string
	}{
		{Key{TMDB: 603, Language: "fi"}, []string{"#sub_tm_m_603_fi_s9", "#sub_tm_m_603_fi_mt_s9"},
			[]string{"#sub_tm_m_603_fil_s9", "#sub_tm_m_6030_fi_s9"}},
		{Key{TMDB: 5, Season: 1, Episode: 2, Language: "fi"}, []string{"#sub_tm_tv_5_1_2_fi_s9", "#sub_tm_tv_5_3_4_fi_mt_s9"},
			[]string{"#sub_tm_tv_5_1_2_fil_s9", "#sub_tm_tv_50_1_2_fi_s9"}},
		{Key{TMDB: 5, Episode: 3, Language: "fi"}, []string{"#sub_tm_tv_5_0_3_fi_s9", "#sub_tm_tv_5_1_2_fi_s9"},
			[]string{"#sub_tm_m_5_fi_s9"}},
	} {
		for want, tags := range map[bool][]string{true: c.yes, false: c.no} {
			for _, tag := range tags {
				if got, err := path.Match(c.key.Pattern(), tag); got != want || err != nil {
					t.Errorf("%s and %s: %v, %v", c.key.Pattern(), tag, got, err)
				}
			}
		}
	}
}

func TestAForgottenAnswerIsAskedAgain(t *testing.T) {
	index := &fakeIndex{}
	posts := &fakePosts{captions: map[int]string{1: "#sub_tm_m_603_de_s9"}, files: map[int]string{1: german()}}
	source := &Source{Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m := subtitles.Meta{TMDB: 603, Size: 9}
	find := func() *subtitles.SubFile { return source.Lookup(context.Background(), m, "de", false, 90*60) }

	find()
	index.entries = []hashindex.Entry{{Channel: "subs", Message: 1, Tag: "#sub_tm_m_603_de_s9"}}
	if find() != nil {
		t.Fatal("the answer was not remembered")
	}
	source.Announce(nil)
	if find() == nil {
		t.Error("the announced subtitle was not found")
	}
}

func TestOnlyAnAnnouncedLookupWaitsForABusyAccount(t *testing.T) {
	index := &fakeIndex{entries: []hashindex.Entry{{Channel: "subs", Message: 1, Tag: "#sub_tm_m_603_de_s9"}}}
	posts := &fakePosts{captions: map[int]string{1: "#sub_tm_m_603_de_s9"}, files: map[int]string{1: german()}, busy: 2}
	now := time.Now()
	source := &Source{
		Index: index, Posts: posts, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), BusyWait: time.Millisecond,
		Now: func() time.Time { return now },
	}
	find := func() *subtitles.SubFile {
		return source.Lookup(context.Background(), subtitles.Meta{TMDB: 603, Size: 9}, "de", false, 90*60)
	}
	if find() != nil || posts.busy != 1 {
		t.Fatalf("an ordinary lookup waited, %d left", posts.busy)
	}
	source.Announce([]string{"#sub_tm_m_603_de"})
	// Every lookup of the announced subtitle waits, such as that of a second copy of the film.
	for range 2 {
		posts.busy = 2
		if find() == nil {
			t.Fatal("the busy account was not asked again")
		}
	}
	now = now.Add(awaitFor)
	posts.busy = 1
	if find() != nil {
		t.Error("a lookup long after the announcement waited")
	}
}

func TestAnAnnouncementKeepsThePauseOfTheIndex(t *testing.T) {
	now := time.Now()
	source := &Source{
		Index: &fakeIndex{err: errors.New("slow down")}, Posts: &fakePosts{}, Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	source.Lookup(context.Background(), subtitles.Meta{TMDB: 603}, "de", false, 0)
	if got := source.Announce(nil); !got.Equal(now.Add(pause)) {
		t.Errorf("asked again at %v, not after the pause", got)
	}
}
