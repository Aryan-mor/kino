package subindex

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/hashindex"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tguser"
)

const (
	// pageSize is how many links the index answers with at once.
	pageSize = 30
	// Each channel of a candidate costs a name lookup, which Telegram limits.
	maxChannels   = 4
	maxCandidates = 8
	maxFileBytes  = 1 << 20
	// openFor is the longest opening and downloading the posts of one lookup may take.
	openFor = 90 * time.Second
	// busyWait is how long a busy account is given before the posts are asked for again.
	busyWait = 5 * time.Second
	// awaitFor is how long after an announcement its lookups wait for a busy account, which covers a slow
	// pass over the files it made due.
	awaitFor = time.Hour
	// pause leaves the index alone after it failed, so a check never waits on it again and again.
	pause    = 5 * time.Minute
	keepFor  = 10 * time.Minute
	maxCache = 256
)

// Index is the part of the hashtag index a lookup needs.
type Index interface {
	Query(ctx context.Context, pattern string) ([]hashindex.Entry, error)
}

// Posts opens public posts with the signed-in account.
type Posts interface {
	// HasAccount reports whether an account is signed in and can open posts.
	HasAccount() bool
	PostsByLink(ctx context.Context, refs []tguser.PostRef) ([]tguser.SearchHit, error)
	DownloadMessage(ctx context.Context, ref tguser.SourceRef, messageID int, maxBytes int64) (string, []byte, error)
}

// Source finds subtitles other installations posted. It implements subtitles.SharedSource.
type Source struct {
	Index Index
	Posts Posts
	Log   *slog.Logger
	// Pin keeps one lookup on one account, because what an account got for a post is of no use to
	// another. Nil leaves the choice to Posts.
	Pin func(context.Context) context.Context
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// OpenFor limits how long the posts are read. Zero means 90 seconds.
	OpenFor time.Duration
	// BusyWait is the pause while the account is busy. Zero means 5 seconds.
	BusyWait time.Duration

	mu sync.Mutex
	// A failed question stops only the next questions. Posts that fail stop the whole lookup.
	indexPausedUntil time.Time
	postsPausedUntil time.Time
	cache            map[string]cached
	// awaited is until when the lookups of an announced subtitle wait for a busy account.
	awaited map[string]time.Time
}

type cached struct {
	entries []hashindex.Entry
	at      time.Time
}

// Lookup returns a subtitle for the video, made by a person or by a machine as asked. A miss and a
// failure are both nil, so the other sources still run.
func (s *Source) Lookup(ctx context.Context, m subtitles.Meta, language string, machine bool, seconds int) *subtitles.SubFile {
	want := Key{TMDB: m.TMDB, Season: m.Season, Episode: m.Episode, Language: language, Machine: machine, Size: m.Size}
	prefix := want.Prefix()
	// Without an account no post can be opened, so the index is not told what is being watched.
	if prefix == "" || !s.Posts.HasAccount() || s.resting() {
		return nil
	}
	refs := candidates(s.entries(ctx, want), want)
	if len(refs) == 0 || s.resting() {
		return nil
	}
	if s.Pin != nil {
		ctx = s.Pin(ctx)
	}
	// Telegram may make an account wait for as long as the caller does.
	limit := s.OpenFor
	if limit == 0 {
		limit = openFor
	}
	open, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	hits, err := s.Posts.PostsByLink(open, refs)
	// An announced subtitle gets only this look, so a busy account is waited for. An ordinary check goes
	// on to the other sources at once.
	wait := s.announced(prefix)
	for wait && errors.Is(err, tguser.ErrNoFreeSession) && sleep(open, cmp.Or(s.BusyWait, busyWait)) {
		hits, err = s.Posts.PostsByLink(open, refs)
	}
	if err != nil && !errors.Is(err, tguser.ErrNoFreeSession) {
		s.rest(ctx, "cannot open shared subtitles", err)
	}
	// A file posted for this very video is tried before one for another file of the title.
	slices.SortStableFunc(hits, func(a, b tguser.SearchHit) int { return rank(a, want) - rank(b, want) })
	for _, hit := range hits {
		if file := s.open(open, hit, m, want, seconds); file != nil {
			return file
		}
		if open.Err() != nil {
			s.rest(ctx, "reading shared subtitles took too long", open.Err())
			break
		}
	}
	return nil
}

// Announce drops the answers of the index, because it announced something newer under these prefixes.
// It returns when both the index and the posts are asked again, which may be past.
func (s *Source) Announce(prefixes []string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = nil
	resumes := s.postsPausedUntil
	if s.indexPausedUntil.After(resumes) {
		resumes = s.indexPausedUntil
	}
	from := s.now()
	if resumes.After(from) {
		from = resumes
	}
	if s.awaited == nil {
		s.awaited = map[string]time.Time{}
	}
	for _, p := range prefixes {
		s.awaited[p] = from.Add(awaitFor)
	}
	return resumes
}

// announced reports that a subtitle was announced under the prefix a short while ago.
func (s *Source) announced(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.awaited[prefix])
}

// sleep waits, and reports false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (s *Source) resting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.postsPausedUntil)
}

// rest leaves shared subtitles alone for a while, unless it was the caller that gave up.
func (s *Source) rest(ctx context.Context, why string, err error) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.postsPausedUntil = s.now().Add(pause)
	s.Log.Warn(why+", leaving shared subtitles alone for a while", "err", err)
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// entries are the links to choose from. One question covers what people and machines made, because
// the index takes only so many a minute.
func (s *Source) entries(ctx context.Context, want Key) []hashindex.Entry {
	found := s.query(ctx, want.Prefix()+"_*")
	if len(found) < pageSize {
		return found
	}
	// A full page may have left out the post made for this very file, or behind many translations,
	// what a person made.
	kind := want.Prefix() + "_s*"
	if want.Machine {
		kind = want.Prefix() + "_mt_s*"
	}
	return slices.Concat(s.query(ctx, want.Tag()), s.query(ctx, kind), found)
}

// query asks the index, and remembers the answer for the second question about the same title.
func (s *Source) query(ctx context.Context, prefix string) []hashindex.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if c, ok := s.cache[prefix]; ok && now.Sub(c.at) < keepFor {
		return c.entries
	}
	if now.Before(s.indexPausedUntil) {
		return nil
	}
	entries, err := s.Index.Query(ctx, prefix)
	if err != nil {
		if ctx.Err() == nil {
			s.indexPausedUntil = now.Add(pause)
			s.Log.Warn("shared subtitle lookup failed, leaving the index alone for a while", "err", err)
		}
		return nil
	}
	s.Log.Info("shared subtitle lookup answered", "query", prefix, "posts", len(entries))
	if len(s.cache) >= maxCache || s.cache == nil {
		s.cache = map[string]cached{}
	}
	s.cache[prefix] = cached{entries: entries, at: now}
	return entries
}

// candidates are the posts worth opening, those for a video of the same size first.
func candidates(entries []hashindex.Entry, want Key) []tguser.PostRef {
	var fitting []hashindex.Entry
	for _, e := range entries {
		key, ok := ParseTag(e.Tag)
		// A search for fi also answers with fil, so the whole key is compared.
		if ok && key.Prefix() == want.Prefix() && key.Machine == want.Machine {
			fitting = append(fitting, e)
		}
	}
	other := func(e hashindex.Entry) int {
		if key, _ := ParseTag(e.Tag); key.Size == want.Size {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(fitting, func(a, b hashindex.Entry) int { return other(a) - other(b) })
	var refs []tguser.PostRef
	channels, seen := map[string]bool{}, map[tguser.PostRef]bool{}
	for _, e := range fitting {
		if len(refs) == maxCandidates {
			break
		}
		ref := tguser.PostRef{Channel: e.Channel, Message: e.Message}
		if seen[ref] || !channels[e.Channel] && len(channels) == maxChannels {
			continue
		}
		channels[e.Channel], seen[ref] = true, true
		refs = append(refs, ref)
	}
	return refs
}

func rank(hit tguser.SearchHit, want Key) int {
	if key, ok := ParseTag(hit.Caption); ok && key.Size == want.Size {
		return 0
	}
	return 1
}

// open downloads one post and returns its file when it can be the wanted subtitle. A stranger posted
// it, so nothing the post says is taken on trust.
func (s *Source) open(ctx context.Context, hit tguser.SearchHit, m subtitles.Meta, want Key, seconds int) *subtitles.SubFile {
	key, ok := ParseTag(hit.Caption)
	if !ok || key.Prefix() != want.Prefix() || key.Machine != want.Machine || hit.Video || hit.Size > maxFileBytes {
		return nil
	}
	// The times of a subtitle for another file fit only when the picture size, and so most often the
	// release, is the same.
	if key.Size != want.Size && !subtitles.SameQuality(m.Quality, subtitles.FileQuality(hit.Name, hit.Caption)) {
		return nil
	}
	ref := tguser.SourceRef{ChannelID: hit.ChannelID, AccessHash: hit.AccessHash}
	name, data, err := s.Posts.DownloadMessage(ctx, ref, hit.MessageID, maxFileBytes)
	if err != nil {
		s.Log.Warn("cannot download a shared subtitle", "message", hit.MessageID, "err", err)
		return nil
	}
	if name == "" {
		name = hit.Name
	}
	file := subtitles.DecodeFile(name, data, want.Language)
	if !subtitles.Plausible(file, want.Language, seconds) {
		return nil
	}
	file.Machine = want.Machine
	return &file
}
