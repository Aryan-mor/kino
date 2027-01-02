// Package intake turns the raw files that people post in the library channel into signed posts.
//
// The state of a file is written in its own caption, on the first line, so anyone who opens the
// channel sees it and every installation can read it. A bot that takes a file for review edits
// that line and signs a claim under it. Nothing else is posted.
//
//	raw file      review -> indexed (its signed post exists) or rejected
//	signed post   subtitles -> ready
//
// Mirrors copy only posts that are ready.
package intake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gotd/td/tgerr"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/fileid"
	"github.com/Aryan-mor/kino/internal/hold"
	"github.com/Aryan-mor/kino/internal/idscan"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/tmdb"
)

const (
	batchSize = 100
	// backfillBatches is how many batches of old history one pass reads while the channel is not yet
	// covered down to its first message.
	backfillBatches = 20
	cursorKey       = "forum.cursor"
	// maxTries is how many failed passes one file gets before it is rejected with the error.
	// A pass runs every minute.
	maxTries = 10
	// maxPerPass is how many files one pass takes up. A pass runs every minute, which keeps the
	// pace of edits and reposts well under Telegram's limits.
	maxPerPass = 5
	// hintLookback is how far behind the cursor a TMDB reply is still read. A reply is not a
	// file, so the pass that first saw it moved on, and later passes have to look back for it.
	hintLookback = batchSize
	// reparseKey is set once the rejected files have been given one more pass after the
	// parser learned to read a title shortened to initials. reparseAtKey is how far that walk got.
	// A new pass needs a new pair of keys.
	reparseKey   = "inbox.reparse_initials"
	reparseAtKey = "inbox.reparse_initials_at"
	// claimFor is how long a claim is held before another installation may take the file.
	claimFor = 2 * time.Hour
	// claimSettle is how long Claim waits before it reads its own claim back.
	claimSettle = 4 * time.Second
)

// transient marks an error that says nothing about the file: Telegram or Jellyfin did not answer.
// It never counts towards maxTries.
type transient struct{ err error }

func (t transient) Error() string { return t.err.Error() }
func (t transient) Unwrap() error { return t.err }

// Telegram is the bot pool, narrowed to what the pipeline posts and reads.
type Telegram interface {
	Messages(ctx context.Context, ids []int) ([]media.Message, error)
	ReadyBot() (int64, error)
	Repost(ctx context.Context, botID int64, sourceID int, caption string) (int, error)
	EditCaption(ctx context.Context, botID int64, messageID int, caption string) error
	DeleteMessages(ctx context.Context, ids []int) error
}

// Probe is what the head of a file reveals.
type Probe struct {
	Tracks  []sign.Track
	Seconds int
	// Audio is every audio stream of the file.
	Audio []naming.AudioIn
}

// Service runs the inbox pipeline until ctx ends.
type Service struct {
	Cat   *catalog.Catalog
	TG    Telegram
	Key   *sign.Key
	Trust *sign.Trust
	Check *sign.Checker
	// Bots are this installation's bot user ids.
	Bots []int64
	// turn picks which bot edits first, so the edits go round the bots.
	turn atomic.Uint32
	// Identify fills a TMDB id when the file name has none. episode selects a series search.
	// Nil leaves that file waiting.
	Identify func(ctx context.Context, title string, year int, episode bool) (tmdb int, imdb string, ok bool, err error)
	// Refused hears about a document the library turned down. Nil tells nobody.
	Refused func(ctx context.Context, docID int64)
	// Lang is the preferred subtitle language, shown first in the readable caption.
	Lang string
	// OriginalLanguage returns the language a film or series was made in, such as "en". It tells
	// the original audio track from a dub. Nil, or an empty answer, leaves that to tags in the names.
	OriginalLanguage func(ctx context.Context, tmdb int, episode bool) (string, error)
	// Film reads the film with a TMDB id, to check an id that came alone. tmdb.ErrNotFound says
	// no film has it. Nil skips the check.
	Film func(ctx context.Context, id int) (tmdb.Title, error)
	// Inspect reads the running time and the soft subtitle tracks from the head of the file. Nil
	// records none.
	Inspect func(ctx context.Context, messageID int) (Probe, error)
	// Fingerprint reads the first and last blocks of the file for its content hashes. Nil leaves
	// them out of the line.
	Fingerprint func(ctx context.Context, f media.File) (fileid.Sample, error)
	// Sizes is the picture sizes the library keeps. A file outside them is never posted again. Nil
	// keeps every size.
	Sizes func() indexqual.Set
	// Blocks measures a file whose name and message do not say its size.
	Blocks indexqual.BlockReader
	// Settle overrides claimSettle. Zero keeps the default.
	Settle time.Duration
	// Subtitles is true when this installation prepares subtitles. A post then starts as
	// "subtitles" and becomes "ready" when that is done. Otherwise it is ready at once.
	Subtitles bool
	// Extracts reports whether the rules want the subtitles of a file prepared. Nil means every file.
	Extracts func(media.File) bool
	// DeleteOriginals is the fallback when the catalog has no switch yet.
	DeleteOriginals bool
	// Window is how many empty ids end a walk. Zero uses one batch, which is what the indexer's
	// routine check uses too.
	Window int
	Now    func() time.Time
	Log    *slog.Logger

	mu    sync.Mutex
	tries map[int]int
	// held is the documents that are being published by hand right now.
	held map[int64]bool
}

// Run walks the inbox until ctx ends.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if !hold.Stopped() {
			work, done := hold.Begin(ctx)
			err := s.Pass(work)
			cancelled := work.Err() != nil
			done()
			if err != nil && ctx.Err() == nil && !cancelled {
				s.log().Warn("intake", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-hold.Changed():
		}
	}
}

func (s *Service) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Pass reads new messages, then takes up the files that are still open.
func (s *Service) Pass(ctx context.Context) error {
	if err := s.scan(ctx); err != nil {
		return err
	}
	if err := s.caughtReplies(ctx); err != nil {
		return err
	}
	if err := s.reconsider(ctx); err != nil {
		return err
	}
	if err := s.sift(ctx); err != nil {
		return err
	}
	open, err := s.Cat.OpenInbox(ctx)
	if err != nil {
		return err
	}
	worked := 0
	for _, id := range open {
		if worked >= maxPerPass {
			break
		}
		if s.resting(ctx, id) {
			continue
		}
		did, err := s.one(ctx, id)
		if did {
			worked++
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// One file that cannot be handled must not hold up the ones behind it.
			s.failed(ctx, id, err)
		}
	}
	return nil
}

// failed counts a failed try. After maxTries the file is rejected with the error, so it stops
// coming first in the queue.
func (s *Service) failed(ctx context.Context, id int, err error) {
	var later postponed
	if errors.As(err, &later) {
		s.rest(ctx, id, err)
		return
	}
	var soft transient
	if errors.As(err, &soft) {
		s.log().Warn("inbox file waits", "message", id, "err", err)
		return
	}
	s.mu.Lock()
	if s.tries == nil {
		s.tries = map[int]int{}
	}
	s.tries[id]++
	n := s.tries[id]
	s.mu.Unlock()
	s.log().Warn("inbox file failed", "message", id, "try", n, "err", err)
	if n < maxTries {
		return
	}
	msgs, merr := s.TG.Messages(ctx, []int{id})
	if merr != nil || len(msgs) == 0 || msgs[0].File == nil {
		return
	}
	if rerr := s.reject(ctx, msgs[0].File, fmt.Sprintf("failed %d times: %v", n, err)); rerr != nil {
		s.log().Warn("cannot reject a failed file", "message", id, "err", rerr)
		return
	}
	s.mu.Lock()
	delete(s.tries, id)
	s.mu.Unlock()
}

// scan reads the channel newest first, so a file posted just now is queued before the old history
// is read. The newest id seen is also kept under cursorKey for the pass that looks back at replies.
func (s *Service) scan(ctx context.Context) error {
	window := s.Window
	if window <= 0 {
		window = batchSize
	}
	scan := &idscan.Scan{
		Lookup: s.TG.Messages,
		Store:  s.Cat,
		Name:   "scan.inbox",
		Batch:  batchSize,
		Legacy: func(ctx context.Context) (int, error) {
			raw, err := s.Cat.StateValue(ctx, cursorKey)
			if err != nil {
				return 0, err
			}
			n, _ := strconv.Atoi(raw)
			return n, nil
		},
		Saved: func(ctx context.Context, high int) error {
			return s.Cat.SetStateValue(ctx, cursorKey, strconv.Itoa(high))
		},
		Handle: s.observe,
	}
	if err := scan.Up(ctx, window); err != nil {
		return err
	}
	_, err := scan.Down(ctx, backfillBatches, 3)
	return err
}

// isRaw is a video that a person posted and that no bot has finished with: it has no library line
// and its status line is not "indexed" or "rejected".
func isRaw(f *media.File) bool {
	if f == nil {
		return false
	}
	if _, signed := sign.ParseCaption(f.Caption); signed {
		return false
	}
	switch h, _ := sign.SplitHeader(f.Caption); h.Status {
	case sign.StatusIndexed, sign.StatusRejected:
		return false
	}
	if naming.HomeTitle(f.Caption) != "" {
		return false
	}
	return naming.Section(f.FileName, f.Caption, f.MIME) != naming.SectionMusic
}

func (s *Service) observe(ctx context.Context, m media.Message) error {
	if held, err := s.Cat.MsgHeld(ctx, m.ID); err != nil {
		return err
	} else if held {
		return nil
	}
	if m.File == nil {
		return s.hint(ctx, m)
	}
	if _, signed := sign.ParseCaption(m.File.Caption); signed {
		// Only a verified post closes an inbox file, so a stranger cannot make files vanish from the queue.
		ok, err := s.allow(ctx, *m.File)
		if err != nil {
			s.log().Warn("cannot check a signed post", "message", m.ID, "err", err)
			return nil
		}
		if !ok {
			return nil
		}
		closed, err := s.Cat.CloseInboxDoc(ctx, m.File.DocID)
		for _, id := range closed {
			s.markSource(ctx, id, sign.StatusIndexed, "")
		}
		return err
	}
	if !isRaw(m.File) {
		return nil
	}
	state, _, err := s.Cat.InboxState(ctx, m.ID)
	if err != nil {
		return err
	}
	if state != "" {
		return nil
	}
	next := "open"
	if wrong, err := s.wrongSize(ctx, m.File); err != nil {
		return err
	} else if wrong {
		next = stateSkipped
	}
	return s.setInbox(ctx, m.ID, next, m.File.DocID)
}

// setInbox stores the state of an inbox file and reports a document that was turned down.
func (s *Service) setInbox(ctx context.Context, id int, state string, docID int64) error {
	if err := s.Cat.SetInbox(ctx, id, state, 0, docID); err != nil {
		return err
	}
	if s.Refused != nil && (state == "rejected" || state == stateSkipped) {
		s.Refused(ctx, docID)
	}
	return nil
}

func (s *Service) allow(ctx context.Context, f media.File) (bool, error) {
	if s.Check == nil {
		return true, nil
	}
	return s.Check.Allow(ctx, f)
}

// one takes up an open file. did is true when it changed something in the channel.
func (s *Service) one(ctx context.Context, id int) (did bool, err error) {
	msgs, err := s.TG.Messages(ctx, []int{id})
	if err != nil {
		return false, transient{err}
	}
	if len(msgs) == 0 || !msgs[0].Exists || msgs[0].File == nil {
		s.log().Info("inbox file is gone", "message", id)
		return false, s.Cat.SetInbox(ctx, id, "gone", 0, 0)
	}
	file := msgs[0].File
	if s.isHeld(file.DocID) {
		return false, nil
	}
	if held, err := s.Cat.MsgHeld(ctx, id); err != nil {
		return false, transient{err}
	} else if held {
		return false, nil
	}
	if !isRaw(file) {
		// Another installation finished it, or it is a signed post now.
		h, _ := sign.SplitHeader(file.Caption)
		state := "ready"
		if h.Status == sign.StatusRejected {
			state = "rejected"
		}
		return false, s.setInbox(ctx, id, state, file.DocID)
	}
	// Without a title lookup only a file that already names its TMDB id can go on. The others wait
	// instead of being rejected for something that is not their fault.
	if s.Identify == nil && naming.Parse(file.FileName, file.Caption).TMDBID == 0 {
		return false, nil
	}
	// A document that is already in the library needs no claim and no work.
	if known, err := s.Cat.DocPublished(ctx, file.DocID); err != nil {
		return false, err
	} else if known {
		s.log().Info("inbox file already in the library", "message", id)
		s.markSource(ctx, id, sign.StatusIndexed, "")
		return true, s.finishOriginal(ctx, id, 0, "duplicate")
	}
	// A file this installation already holds was checked before it was claimed.
	if mine, _ := s.claimOn(file, "review"); !mine {
		if skip, measured, err := s.skipSize(ctx, file); err != nil || skip {
			return measured, err
		}
	}
	won, claimed, err := s.take(ctx, file, "review")
	if err != nil || !won {
		return claimed, err
	}
	meta, why, err := s.describe(ctx, file)
	if err != nil {
		return true, err
	}
	if why != "" {
		return true, s.reject(ctx, file, why)
	}
	meta = s.stamp(file, meta)
	readyID, err := s.TG.Repost(ctx, 0, id, s.caption(ctx, file, meta))
	if err != nil {
		return true, err
	}
	s.log().Info("published", "inbox", id, "ready", readyID, "tmdb", meta.TMDB, "status", meta.Status)
	s.markSource(ctx, id, sign.StatusIndexed, "")
	return true, s.finishOriginal(ctx, id, readyID, "ready")
}

// reject marks the raw file and stops.
func (s *Service) reject(ctx context.Context, file *media.File, why string) error {
	s.log().Info("rejected", "message", file.MessageID, "why", why)
	s.markSource(ctx, file.MessageID, sign.StatusRejected, why)
	return s.setInbox(ctx, file.MessageID, "rejected", file.DocID)
}

// markSource writes a final status on a raw file, above what the person wrote. A file whose
// caption cannot be edited keeps the state in the catalog only.
func (s *Service) markSource(ctx context.Context, id int, status, why string) {
	msgs, err := s.TG.Messages(ctx, []int{id})
	if err != nil || len(msgs) == 0 || msgs[0].File == nil {
		return
	}
	if _, signed := sign.ParseCaption(msgs[0].File.Caption); signed {
		return
	}
	caption := sign.WithHeader(status, why, "", sign.StripHeader(msgs[0].File.Caption))
	if err := s.write(ctx, id, msgs[0].File.Caption, caption); err != nil {
		s.log().Warn("cannot write the status on a file", "message", id, "status", status, "err", err)
	}
}

func (s *Service) finishOriginal(ctx context.Context, id, readyID int, state string) error {
	if s.deleteOriginals(ctx) {
		if err := s.TG.DeleteMessages(ctx, []int{id}); err != nil {
			s.log().Warn("cannot delete the inbox original", "message", id, "err", err)
		}
	}
	return s.Cat.SetInbox(ctx, id, state, readyID, 0)
}

func (s *Service) deleteOriginals(ctx context.Context) bool {
	raw, err := s.Cat.StateValue(ctx, "inbox.delete_originals")
	if err != nil || raw == "" {
		return s.DeleteOriginals
	}
	return raw == "true" || raw == "1"
}

// describe builds the signed fields. why is not empty when the file cannot be published, and says
// the reason of the rejection.
func (s *Service) describe(ctx context.Context, file *media.File) (meta sign.Meta, why string, err error) {
	p := naming.Parse(file.FileName, file.Caption)
	// A file a person picked for a film is that film, also when its name does not tell.
	picked, _, err := s.Cat.PickedDoc(ctx, file.DocID)
	if err != nil {
		return sign.Meta{}, "", transient{err}
	}
	if picked > 0 {
		p.AsFilm(picked)
	}
	imdb := ""
	if p.TMDBID == 0 && p.Title != "" && s.Identify != nil {
		id, got, ok, err := s.Identify(ctx, p.Title, p.Year, p.Episode)
		if err != nil {
			return sign.Meta{}, "", transient{err}
		}
		if ok {
			p.TMDBID = id
			imdb = got
		}
	}
	if p.TMDBID <= 0 {
		return sign.Meta{}, whyUnidentified, nil
	}
	if why, err := s.doubt(ctx, p); err != nil {
		return sign.Meta{}, "", postponed{err}
	} else if why != "" {
		return sign.Meta{}, why, nil
	}
	var soft []sign.Track
	var audioIn []naming.AudioIn
	seconds := 0
	if s.Inspect != nil {
		probe, err := s.Inspect(ctx, file.MessageID)
		if err != nil {
			s.log().Warn("cannot read subtitle tracks", "message", file.MessageID, "err", err)
		} else {
			soft, seconds, audioIn = probe.Tracks, probe.Seconds, probe.Audio
		}
	}
	audio := s.audioOf(ctx, audioIn, p, file)
	hash, osdb := "", ""
	if s.Fingerprint != nil {
		sample, err := s.Fingerprint(ctx, *file)
		if err != nil {
			return sign.Meta{}, "", readFailure(err)
		}
		hash, osdb = sample.Hash(), sample.OSDb()
	}
	kind := "m"
	if p.Episode {
		kind = "e"
	}
	return sign.Meta{
		Kind: kind, TMDB: p.TMDBID, IMDb: imdb, Quality: p.Label,
		Season: p.Season, Episode: p.Number, Soft: soft, Audio: audio, Duration: seconds,
		Hash: hash, OSDb: osdb,
		Hard: naming.HardSub(file.FileName, file.Caption),
	}, "", nil
}

// audioOf names the audio tracks and says which are dubs. Not knowing the original language is not
// an error: the roles then come from tags in the names, or stay empty.
func (s *Service) audioOf(ctx context.Context, in []naming.AudioIn, p naming.Parsed, file *media.File) []sign.AudioTrack {
	if len(in) == 0 {
		return nil
	}
	original := ""
	if s.OriginalLanguage != nil {
		got, err := s.OriginalLanguage(ctx, p.TMDBID, p.Episode)
		if err != nil {
			s.log().Debug("cannot read the original language", "tmdb", p.TMDBID, "err", err)
		}
		original = got
	}
	return naming.AudioTracks(in, original, file.FileName+" "+sign.StripHeader(file.Caption))
}

// caption is the whole post: the status line, the readable head, the signed machine line, and the
// hashtag last. The line is fitted so that all of it stays inside Telegram's caption length.
func (s *Service) caption(ctx context.Context, file *media.File, meta sign.Meta) string {
	h := s.headOf(file, meta)
	if h.Source == "" {
		h.Source = s.originLine(ctx, file.DocID)
	}
	return s.compose(meta.Status, h, "", meta)
}

// originLine is the source line for a document copied from another channel, or empty when this
// file was not copied.
func (s *Service) originLine(ctx context.Context, docID int64) string {
	if docID == 0 || s.Cat == nil {
		return ""
	}
	src, ok, err := s.Cat.CopyOrigin(ctx, docID)
	if err != nil {
		s.log().Warn("cannot read the source of a file", "doc", docID, "err", err)
		return ""
	}
	if !ok {
		return ""
	}
	return naming.SourceLine(src.Title, src.Username)
}

// compose lays out a library post. claimLine is empty unless somebody is working on it.
// The title, the content hash, and the hashtag stay. Everything else is shortened, and when the
// caption would pass Telegram's limit the lesser details are dropped one at a time.
func (s *Service) compose(status string, h naming.Head, claimLine string, meta sign.Meta) string {
	tag := h.LookupTag()
	signed := meta.WithoutUnknown()
	for {
		head := naming.Caption(h)
		top := sign.WithHeader(status, "", claimLine, head)
		reserve := top
		if tag != "" {
			reserve += "\n" + tag
		}
		line := s.Key.Sign(signed)
		out := top + "\n" + line
		if tag != "" {
			out += "\n" + tag
		}
		if sign.CaptionLen(out) <= sign.CaptionLimit {
			return out
		}
		if next, ok := h.Shrink(); ok {
			h = next
			continue
		}
		if next, ok := signed.ShrinkOptional(); ok {
			signed = next
			continue
		}
		// Tracks are the last thing to go. The hash and the hashtag are already in place.
		line = s.Key.Post(reserve, signed)
		out = top + "\n" + line
		if tag != "" {
			out += "\n" + tag
		}
		return out
	}
}

func (s *Service) headOf(file *media.File, m sign.Meta) naming.Head {
	p := naming.Parse(file.FileName, file.Caption)
	audio, sub := naming.TrackLangs(m.Audio, m.Soft, s.Lang)
	return naming.Head{
		Title: p.Title, Year: p.Year, Episode: m.Kind == "e",
		Season: m.Season, Number: m.Episode, TMDB: m.TMDB, IMDb: m.IMDb,
		Label: m.Quality, Soft: naming.ShowTracks(m.Soft, s.Lang), Audio: naming.ShowAudio(m.Audio), Hard: m.Hard,
		Source: naming.SourceIn(file.Caption), AudioLang: audio, SubLang: sub,
	}
}

// claimOn reads who holds a message for this operation: mine, other, or none of them.
func (s *Service) claimOn(f *media.File, op string) (mine, other bool) {
	h, _ := sign.SplitHeader(f.Caption)
	if h.Claim == nil {
		return false, false
	}
	edited := f.Edited
	if edited.IsZero() {
		edited = f.Date
	}
	if !h.Claim.Live(op, f.MessageID, edited, s.now()) {
		return false, false
	}
	if h.Claim.KeyID() == s.Key.KeyID() {
		return true, false
	}
	return false, true
}

// take claims a message by editing its caption, and reports whether this installation holds the
// claim. claimed is true when this call wrote one. A claim written now does not win yet: the next
// pass reads the caption again, and whichever claim is still there is the one that counts. Two
// installations that edit at the same moment therefore agree, because the caption holds one.
func (s *Service) take(ctx context.Context, f *media.File, op string) (won, claimed bool, err error) {
	mine, other := s.claimOn(f, op)
	if other {
		return false, false, nil
	}
	if mine {
		return true, false, nil
	}
	status := sign.StatusReview
	if op == "subs" {
		status = sign.StatusSubtitles
	}
	caption := s.claimCaption(status, s.claimLine(op, f), f)
	if err := s.write(ctx, f.MessageID, f.Caption, caption); err != nil {
		return false, false, err
	}
	return false, true, nil
}

// claimLine signs a claim that differs from the one already on the post. A claim holds no time of
// its own: it counts from the caption's edit date. Writing the same line again edits nothing, so
// the claim would stay expired and the file would block the queue for ever.
func (s *Service) claimLine(op string, f *media.File) string {
	ttl := int(claimFor / time.Second)
	if h, _ := sign.SplitHeader(f.Caption); h.Claim != nil && h.Claim.TTL == ttl {
		ttl++
	}
	return s.Key.SignClaim(op, f.MessageID, ttl)
}

// claimCaption puts a claim on a post and keeps the result inside Telegram's caption limit.
// A signed post is laid out again, so a long track list can shrink. A raw caption is trimmed
// from the end.
func (s *Service) claimCaption(status, claim string, f *media.File) string {
	body := sign.StripHeader(f.Caption)
	meta, ok := sign.ParseCaption(body)
	if !ok {
		return fitPlain(status, claim, body)
	}
	if status == sign.StatusSubtitles {
		meta.Status = sign.StatusSubtitles
	}
	return s.compose(status, s.headOf(f, meta), claim, meta)
}

// fitPlain keeps a claim above an unsigned caption by dropping lines, then runes, from the end.
func fitPlain(status, claim, body string) string {
	caption := sign.WithHeader(status, "", claim, body)
	lines := strings.Split(body, "\n")
	for sign.CaptionLen(caption) > sign.CaptionLimit && len(lines) > 1 {
		lines = lines[:len(lines)-1]
		body = strings.Join(lines, "\n")
		caption = sign.WithHeader(status, "", claim, body)
	}
	for sign.CaptionLen(caption) > sign.CaptionLimit && body != "" {
		_, size := utf8.DecodeLastRuneInString(body)
		if size == 0 {
			break
		}
		body = strings.TrimRight(body[:len(body)-size], " \n")
		caption = sign.WithHeader(status, "", claim, body)
	}
	return caption
}

// write sets a caption. The first bot to try changes with every call, so the bots take turns. If
// that bot is refused, the next one is tried. An error that no other bot could fix, such as a
// caption that is too long, stops at once instead of being repeated on every bot. The catalog row,
// if there is one, follows. A caption that is already in place is not sent again.
func (s *Service) write(ctx context.Context, messageID int, current, caption string) error {
	// Last guard: no caption leaves here longer than Telegram allows.
	caption = sign.Fit(caption)
	if caption == current {
		return nil
	}
	var last error
	start := int(s.turn.Add(1)) % max(len(s.Bots), 1)
	for i := range s.Bots {
		bot := s.Bots[(start+i)%len(s.Bots)]
		if last = s.TG.EditCaption(ctx, bot, messageID, caption); last == nil {
			_ = s.Cat.SetCaption(ctx, messageID, caption)
			return nil
		}
		if tgerr.Is(last, "MEDIA_CAPTION_TOO_LONG", "MESSAGE_ID_INVALID") || ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		last = errors.New("no bot is configured")
	}
	return fmt.Errorf("edit caption: %w", last)
}

// fresh reads a message again, because a row of the catalog can be an hour old.
func (s *Service) fresh(ctx context.Context, id int) (*media.File, error) {
	msgs, err := s.TG.Messages(ctx, []int{id})
	if err != nil {
		return nil, transient{err}
	}
	if len(msgs) == 0 || !msgs[0].Exists || msgs[0].File == nil {
		return nil, nil
	}
	return msgs[0].File, nil
}

// Claim reports whether this installation should prepare the subtitles of a signed post. It
// writes the claim in the post's caption, under the status line, and reads it back after a short
// wait. Winning or losing in the same call means one file is claimed at a time. A claim written for
// every waiting file would lapse long before most of them had their turn.
func (s *Service) Claim(ctx context.Context, f media.File) (bool, error) {
	won, claimed, err := s.tryClaim(ctx, f)
	if err != nil || won || !claimed {
		return won, err
	}
	settle := s.Settle
	if settle <= 0 {
		settle = claimSettle
	}
	select {
	case <-time.After(settle):
	case <-ctx.Done():
		return false, ctx.Err()
	}
	won, _, err = s.tryClaim(ctx, f)
	return won, err
}

// tryClaim reads the post and takes it when it is free. claimed is true when this call wrote the
// claim, which does not win yet.
func (s *Service) tryClaim(ctx context.Context, f media.File) (won, claimed bool, err error) {
	cur, err := s.fresh(ctx, f.MessageID)
	if err != nil || cur == nil {
		return false, false, err
	}
	if h, _ := sign.SplitHeader(cur.Caption); h.Status == sign.StatusReady {
		return true, false, nil // finished already, nobody else needs the file
	}
	return s.take(ctx, cur, "subs")
}

// Resign marks a signed post ready: the subtitles are done. The machine line is signed again with
// this installation's key, and the claim is dropped. A post another installation signed is
// finished the same way, because the subtitles are what this installation holds.
func (s *Service) Resign(ctx context.Context, f media.File, archiveHash string) error {
	return s.edit(ctx, f.MessageID, true, func(meta sign.Meta) (sign.Meta, bool) {
		subs := "no"
		if archiveHash != "" {
			subs = "yes"
		}
		if meta.Status == sign.StatusReady && meta.Subs == subs && meta.ArchiveHash == archiveHash {
			return meta, false
		}
		meta.Status = sign.StatusReady
		meta.Subs = subs
		meta.ArchiveHash = archiveHash
		return meta, true
	})
}

// ArchiveCaption is the caption of the subtitle archive posted for a signed post: the title, a
// signed line that names the video and the archive, and the same hashtag as the video, so one search
// finds both. It returns an empty string when the post cannot be read.
func (s *Service) ArchiveCaption(ctx context.Context, f media.File, archiveHash string, tracks []sign.Track) string {
	h, meta, ok := s.signedHead(ctx, f)
	if !ok {
		return ""
	}
	subs := sign.Subs{DocID: f.DocID, VideoHash: meta.Hash, ArchiveHash: archiveHash, Tracks: sign.KnownTracks(tracks)}
	return s.subsCaption("💬 "+titleOf(h), subs, h.LookupTag())
}

// SubtitleCaption is the caption of one subtitle file posted under a signed post. A machine translation says
// so, to a person and in its signed line, and has no language hashtag: a search for a subtitle in that
// language must not take it for a person's work. It returns an empty string when the post cannot be read.
func (s *Service) SubtitleCaption(ctx context.Context, f media.File, hash string, track sign.Track, machine bool) string {
	h, meta, ok := s.signedHead(ctx, f)
	if !ok {
		return ""
	}
	head := "💬 " + titleOf(h)
	episode := meta.Kind == "e"
	tags := naming.Tag(episode, meta.TMDB, meta.Season, meta.Episode)
	if machine {
		head += "\n🤖 Machine translation"
		track.Codec += ".mt"
	} else if tagged := naming.TagWith(episode, meta.TMDB, meta.Season, meta.Episode, "", track.Lang); tagged != tags {
		tags += " " + tagged
	}
	subs := sign.Subs{DocID: f.DocID, VideoHash: meta.Hash, ArchiveHash: hash, Tracks: []sign.Track{track}}
	return s.subsCaption(head, subs, tags)
}

// signedHead reads the signed post of a file again, because its caption may have changed.
func (s *Service) signedHead(ctx context.Context, f media.File) (naming.Head, sign.Meta, bool) {
	file, err := s.fresh(ctx, f.MessageID)
	if err != nil || file == nil {
		file = &f
	}
	_, body := sign.SplitHeader(file.Caption)
	meta, ok := sign.ParseCaption(body)
	if !ok {
		return naming.Head{}, sign.Meta{}, false
	}
	return s.headOf(file, meta), meta, true
}

func titleOf(h naming.Head) string {
	if h.Title == "" {
		return "Untitled"
	}
	return h.Title
}

// subsCaption signs subs between head and the hashtags. Tracks are left out from the end until it fits.
func (s *Service) subsCaption(head string, subs sign.Subs, tags string) string {
	for {
		out := head + "\n" + s.Key.SignSubs(subs)
		if tags != "" {
			out += "\n" + tags
		}
		if sign.CaptionLen(out) <= sign.CaptionLimit {
			return out
		}
		if len(subs.Tracks) == 0 {
			return sign.Fit(out)
		}
		subs.Tracks = subs.Tracks[:len(subs.Tracks)-1]
	}
}

// FillIMDb writes an IMDb id Jellyfin learned after probing, and signs the caption again.
func (s *Service) FillIMDb(ctx context.Context, f media.File, imdb string) error {
	if imdb == "" {
		return nil
	}
	return s.edit(ctx, f.MessageID, false, func(meta sign.Meta) (sign.Meta, bool) {
		// An episode's item carries its own IMDb id, and the signed id is the series'.
		if meta.IMDb != "" || meta.Kind == "e" {
			return meta, false
		}
		meta.IMDb = imdb
		return meta, true
	})
}

// edit re-signs the machine line of a signed post. Unless anyKey is set, a post that carries
// another installation's key is left alone.
func (s *Service) edit(ctx context.Context, messageID int, anyKey bool, change func(sign.Meta) (sign.Meta, bool)) error {
	file, err := s.fresh(ctx, messageID)
	if err != nil || file == nil {
		return err
	}
	h, body := sign.SplitHeader(file.Caption)
	meta, ok := sign.ParseCaption(body)
	if !ok || (!anyKey && meta.KeyID != s.Key.KeyID()) {
		return nil
	}
	next, do := change(meta)
	if !do {
		return nil
	}
	hd := s.headOf(file, next)
	status, claimLine := h.Status, h.ClaimLine
	if next.Status == sign.StatusReady {
		status, claimLine = sign.StatusReady, ""
	}
	return s.write(ctx, messageID, file.Caption, s.compose(status, hd, claimLine, next))
}

// reconsider gives each rejected file one more look. A file the parser can now place as an
// episode is put back in the queue. One that still cannot be placed stays rejected.
func (s *Service) reconsider(ctx context.Context) error {
	done, err := s.Cat.StateValue(ctx, reparseKey)
	if err != nil || done == "1" {
		return err
	}
	raw, err := s.Cat.StateValue(ctx, reparseAtKey)
	if err != nil {
		return err
	}
	at, _ := strconv.Atoi(raw)
	ids, err := s.Cat.InboxAfter(ctx, "rejected", at, maxPerPass)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return s.Cat.SetStateValue(ctx, reparseKey, "1")
	}
	for _, id := range ids {
		if err := s.Cat.SetStateValue(ctx, reparseAtKey, strconv.Itoa(id)); err != nil {
			return err
		}
		if err := s.reopenNamed(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// reopenNamed clears a rejection when the file name or caption now says which episode it is, or
// which film an unidentified file holds.
func (s *Service) reopenNamed(ctx context.Context, id int) error {
	msgs, err := s.TG.Messages(ctx, []int{id})
	if err != nil || len(msgs) == 0 || !msgs[0].Exists || msgs[0].File == nil {
		return err
	}
	file := msgs[0].File
	h, _ := sign.SplitHeader(file.Caption)
	if h.Status != sign.StatusRejected {
		return nil
	}
	p := naming.Parse(file.FileName, file.Caption)
	// A uuid with an episode number copied into the caption is still not a title.
	titled := p.Title != "" && !naming.WeakTitle(p.Title)
	named := h.Why == whyUnidentified && !p.SeriesOnly && (p.TMDBID > 0 || titled && p.Year > 0)
	if !named && !(titled && p.Episode) {
		return nil
	}
	if err := s.write(ctx, id, file.Caption, sign.StripHeader(file.Caption)); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.tries, id)
	s.mu.Unlock()
	s.log().Info("reopened a rejected file", "message", id, "tmdb", p.TMDBID, "title", p.Title, "season", p.Season, "episode", p.Number)
	return s.Cat.SetInbox(ctx, id, "open", 0, file.DocID)
}

// caughtReplies reads the messages just behind the cursor. A TMDB reply is not a video, so the
// pass that first walked over it left it there. Looking back is what makes that reply count.
func (s *Service) caughtReplies(ctx context.Context) error {
	raw, err := s.Cat.StateValue(ctx, cursorKey)
	if err != nil {
		return err
	}
	cursor, _ := strconv.Atoi(raw)
	if cursor < 1 {
		return nil
	}
	start := cursor - hintLookback + 1
	if start < 1 {
		start = 1
	}
	msgs, err := s.TG.Messages(ctx, idRange(start, cursor-start+1))
	if err != nil {
		return err
	}
	for _, m := range msgs {
		if !m.Exists || m.File != nil {
			continue
		}
		if err := s.hint(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// hint reopens a rejected file when a reply names its TMDB film, or one episode of a series.
// Whoever can post in the library channel can do this, the same as putting a tmdbid in a file name.
func (s *Service) hint(ctx context.Context, m media.Message) error {
	if m.ReplyTo == 0 || !naming.HintReady(m.Text) {
		return nil
	}
	state, _, err := s.Cat.InboxState(ctx, m.ReplyTo)
	if err != nil {
		return err
	}
	// The file is already in the library, so the reply has done its job.
	if state == "ready" || state == "duplicate" {
		s.dropHint(ctx, m.ID)
		return nil
	}
	if state != "rejected" {
		return nil
	}
	msgs, err := s.TG.Messages(ctx, []int{m.ReplyTo})
	if err != nil {
		return err
	}
	if len(msgs) == 0 || !msgs[0].Exists || msgs[0].File == nil {
		return nil
	}
	file := msgs[0].File
	body := sign.StripHeader(file.Caption)
	line := strings.TrimSpace(m.Text)
	// The link is already on the file and it is still rejected, so applying it again would loop.
	if line == "" || strings.Contains(body, line) {
		return nil
	}
	if body != "" {
		body += "\n"
	}
	body += line
	if err := s.write(ctx, file.MessageID, file.Caption, body); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.tries, file.MessageID)
	s.mu.Unlock()
	s.log().Info("reopened from a tmdb reply", "message", file.MessageID, "reply", m.ID, "tmdb", naming.Parse("", line).TMDBID)
	return s.Cat.SetInbox(ctx, file.MessageID, "open", 0, file.DocID)
}

// dropHint removes a TMDB reply once the file it points at has been accepted.
func (s *Service) dropHint(ctx context.Context, id int) {
	if err := s.TG.DeleteMessages(ctx, []int{id}); err != nil {
		s.log().Warn("cannot delete a tmdb reply", "message", id, "err", err)
		return
	}
	s.log().Info("deleted tmdb reply", "message", id)
}

func idRange(start, n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = start + i
	}
	return ids
}
