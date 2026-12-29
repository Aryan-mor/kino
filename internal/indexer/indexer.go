// Package indexer keeps the catalog and the .strm tree in step with the channel.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/autofilter"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/idscan"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/subtitles"
)

// errSkip means the file is not a film or an episode and was not identified, so it stays out of
// the library. The message id still advances, and a later edit is not replayed.
var errSkip = errors.New("unidentified")

const (
	batchSize = 100
	// FullWindow is how many empty ids a full walk tolerates before it stops. Bots
	// cannot read channel history, so ids are probed in order and a long run of
	// deleted messages looks the same as the end of the channel.
	FullWindow = 2000
	// IncrementalWindow is the empty run tolerated by a routine check for new messages.
	IncrementalWindow = batchSize
	// backfillPerCheck is how many batches of old history a routine check reads when the channel
	// is not yet covered down to its first message.
	backfillPerCheck = 20
	callTimeout      = 5 * time.Minute
	defaultPace      = 150 * time.Millisecond
)

// Source reads messages from the channel.
type Source interface {
	Messages(ctx context.Context, ids []int) ([]media.Message, error)
	Thumbnail(ctx context.Context, messageID int) ([]byte, error)
	DeleteMessages(ctx context.Context, ids []int) error
}

// ArchivePrefix starts the name of a subtitle archive this service made. The indexer only needs
// to tell those apart from files the user posted, which it must never delete.
const ArchivePrefix = "jftg-subs-"

// BlockRemover drops cached data of a document.
type BlockRemover interface {
	RemoveDoc(doc int64) error
}

// Identifier finds the TMDB id of a movie from its title. ok is false when the title is unknown
// or ambiguous.
type Identifier interface {
	Movie(ctx context.Context, title string) (tmdbID int, ok bool, err error)
}

// Indexer syncs the channel into the catalog and library.
type Indexer struct {
	src    Source
	cat    *catalog.Catalog
	lib    *library.Library
	blocks BlockRemover
	log    *slog.Logger
	pace   time.Duration

	ident Identifier
	mu    sync.Mutex
	known map[string]int // title to TMDB id, 0 for a title that did not resolve

	// personal files every video and photo under Home/, with no title lookup. It is the
	// Home Videos and Photos channel, which nothing fills except a person.
	personal bool

	// keepUnmatched keeps a film whose title names no TMDB entry.
	keepUnmatched bool

	// signed turns on the shared library: a post with a library line must verify, and it takes the
	// place of the raw file it was made from. A file with no line is indexed as it always was.
	signed Signed
	fmu    sync.RWMutex

	// Events hears of every file that enters the library. It may be nil.
	Events *events.Bus
	// OnStrm runs after a .strm file is written. Nil does nothing.
	OnStrm func(ctx context.Context)
	// OnLibraryChange runs after a title leaves the catalog or library. Nil does nothing.
	OnLibraryChange func(ctx context.Context)

	// requested reports titles somebody asked for, which the country filter spares.
	requested func(ctx context.Context, tmdb int, episode bool) (bool, error)

	// origin tells where a TMDB film or series comes from. countryEnv is the settings file the
	// auto-add filter is read from. Together they keep an excluded country out of the library.
	origin     func(ctx context.Context, tmdb int, episode bool) (autofilter.Title, error)
	countryEnv string
	// KeepListed applies the country filter to new files only. Titles that are in the library stay.
	KeepListed bool

	// settings is the settings file. The index quality list is read from it on every pass.
	settings string
}

// SetSettings is the settings file. A change of index quality applies on the next scan.
func (x *Indexer) SetSettings(envPath string) { x.settings = envPath }

// SetCountryFilter keeps titles whose country the auto-add filter excludes out of the library.
// lookup tells where a title comes from. envPath is the settings file, read again on every pass.
func (x *Indexer) SetCountryFilter(lookup func(ctx context.Context, tmdb int, episode bool) (autofilter.Title, error), envPath string) {
	x.origin = lookup
	x.countryEnv = envPath
}

// SetRequested spares the titles somebody asked for from the country filter.
func (x *Indexer) SetRequested(requested func(ctx context.Context, tmdb int, episode bool) (bool, error)) {
	x.requested = requested
}

// Signed is the shared-library mode.
// Allow reports that a post with a library line is signed by a key this installation accepts.
// An error means it could not be decided, and the file is then left exactly as it is.
type Signed struct {
	Allow func(ctx context.Context, f media.File) (bool, error)
}

// SetSigned turns on the shared-library mode. Raw files are still indexed as before.
func (x *Indexer) SetSigned(s Signed) {
	x.fmu.Lock()
	x.signed = s
	x.fmu.Unlock()
}

// Downloader reads a whole small file, used for photos in the personal library.
type Downloader interface {
	Download(ctx context.Context, messageID int, docID, size int64) ([]byte, error)
}

// SetPersonal puts this indexer on the personal channel: every video and photo is kept, and
// nothing is matched to a film.
func (x *Indexer) SetPersonal() { x.personal = true }

// KeepUnmatched keeps films that cannot be linked to TMDB, under the title of their file name.
// It is for a server with no way to look a title up, which would otherwise drop all of them.
func (x *Indexer) KeepUnmatched() { x.keepUnmatched = true }

// New returns an Indexer.
func New(src Source, cat *catalog.Catalog, lib *library.Library, blocks BlockRemover, log *slog.Logger) *Indexer {
	return &Indexer{src: src, cat: cat, lib: lib, blocks: blocks, log: log, pace: defaultPace}
}

// SetIdentifier turns on title lookup for movies that come without a year or id. Without it such
// movies get local metadata from their caption.
func (x *Indexer) SetIdentifier(i Identifier) { x.ident = i }

func (x *Indexer) wrote(ctx context.Context) {
	if x.OnStrm != nil {
		x.OnStrm(ctx)
	}
}

// Sync reads the channel newest first. New messages go before anything else: Up reads every id
// above the newest one seen, and the walk down through older history checks for new ones every
// few batches. The marks are kept in the catalog, so an interrupted walk resumes where it stopped.
// A full window walks all the old history, a routine check only a slice of it per call.
// It returns how many videos were added.
func (x *Indexer) Sync(ctx context.Context, window int) (int, error) {
	added := 0
	if err := x.dropExcluded(ctx); err != nil {
		return added, err
	}
	if err := x.syncQuality(ctx); err != nil {
		return added, err
	}
	scan := &idscan.Scan{
		Lookup: x.lookup,
		Store:  x.cat,
		Name:   "scan.main",
		Batch:  batchSize,
		Pace:   x.pace,
		Legacy: x.cat.LastMessageID,
		Saved:  x.cat.SetLastMessageID,
		Handle: func(ctx context.Context, m media.Message) error {
			if m.Attachment != nil {
				if err := x.cat.PutAttachment(ctx, *m.Attachment); err != nil {
					return err
				}
			}
			if m.File == nil {
				return nil
			}
			held, err := x.cat.MsgHeld(ctx, m.ID)
			if err != nil {
				return err
			}
			if held {
				return nil
			}
			if err := x.add(ctx, *m.File); err != nil {
				if errors.Is(err, errSkip) {
					return nil
				}
				return fmt.Errorf("add message %d: %w", m.ID, err)
			}
			added++
			return nil
		},
	}
	if err := scan.Up(ctx, window); err != nil {
		return added, err
	}
	batches := backfillPerCheck
	if window >= FullWindow {
		batches = -1
	}
	_, err := scan.Down(ctx, batches, 3)
	return added, err
}

// Reconcile re-reads every known message, then removes deleted files and picks up
// edits. A file keeps its library path when its name or caption changes, so Jellyfin
// keeps its item and watch state. It returns how many files were removed.
func (x *Indexer) Reconcile(ctx context.Context) (int, error) {
	all, err := x.cat.All(ctx)
	if err != nil {
		return 0, err
	}
	var gone []media.File
	var changed []media.File
	for start := 0; start < len(all); start += batchSize {
		batch := all[start:min(start+batchSize, len(all))]
		ids := make([]int, len(batch))
		for i, f := range batch {
			ids[i] = f.MessageID
		}
		msgs, err := x.lookup(ctx, ids)
		if err != nil {
			return 0, err
		}
		byID := make(map[int]media.Message, len(msgs))
		for _, m := range msgs {
			byID[m.ID] = m
		}
		for _, f := range batch {
			m := byID[f.MessageID]
			if m.File == nil {
				gone = append(gone, f)
				continue
			}
			ok, err := x.allowed(ctx, *m.File)
			if err != nil {
				// Not knowing is not a reason to remove a film and its watch state.
				x.log.Warn("cannot check a post, leaving it as it is", "message", f.MessageID, "err", err)
				continue
			}
			if !ok {
				gone = append(gone, f)
				continue
			}
			if m.File.DocID != f.DocID || m.File.Caption != f.Caption || m.File.FileName != f.FileName {
				next := *m.File
				next.RelPath = f.RelPath
				changed = append(changed, next)
				if m.File.DocID != f.DocID {
					if err := x.blocks.RemoveDoc(f.DocID); err != nil {
						x.log.Warn("cannot drop cached blocks", "message", f.MessageID, "err", err)
					}
				}
			}
		}
		if err := sleep(ctx, x.pace); err != nil {
			return 0, err
		}
	}

	// Every file vanishing at once points at a wrong channel or a Telegram fault, not
	// at a real mass deletion, so leave the library alone.
	if len(all) >= 2 && len(gone) == len(all) {
		x.log.Error("every known message looks deleted, leaving the library untouched", "files", len(all))
		return 0, nil
	}
	for _, f := range changed {
		if err := x.cat.Put(ctx, f); err != nil {
			return 0, err
		}
		x.refreshSidecars(ctx, f)
	}
	for _, f := range gone {
		if err := x.remove(ctx, f); err != nil {
			return 0, fmt.Errorf("remove message %d: %w", f.MessageID, err)
		}
		x.log.Info("file removed", "message", f.MessageID, "path", f.RelPath)
	}
	if err := x.reconcileAttachments(ctx, gone); err != nil {
		return 0, err
	}
	return len(gone), nil
}

func isShared(name string) bool {
	_, ok := subtitles.ParseShared(name)
	return ok
}

// reconcileAttachments drops subtitle files deleted from the channel. A video that lost its archive
// gets a new one. A deleted video's own archive and the subtitles Kino posted under it are deleted too,
// because nothing can use them.
func (x *Indexer) reconcileAttachments(ctx context.Context, goneVideos []media.File) error {
	all, err := x.cat.Attachments(ctx)
	if err != nil || len(all) == 0 {
		return err
	}
	removed := make(map[int]bool, len(goneVideos))
	for _, f := range goneVideos {
		removed[f.MessageID] = true
	}
	var orphans []int
	for start := 0; start < len(all); start += batchSize {
		batch := all[start:min(start+batchSize, len(all))]
		ids := make([]int, len(batch))
		for i, a := range batch {
			ids[i] = a.MessageID
		}
		msgs, err := x.lookup(ctx, ids)
		if err != nil {
			return err
		}
		exists := make(map[int]bool, len(msgs))
		for _, m := range msgs {
			if m.Attachment != nil {
				exists[m.ID] = true
			}
		}
		for _, a := range batch {
			isArchive := strings.HasPrefix(a.FileName, ArchivePrefix)
			switch {
			case !exists[a.MessageID]:
				if err := x.cat.DeleteAttachment(ctx, a.MessageID); err != nil {
					return err
				}
				if isArchive && a.ReplyTo != 0 {
					if err := x.cat.SetExtractState(ctx, a.ReplyTo, ""); err != nil {
						return err
					}
				}
			case (isArchive || isShared(a.FileName)) && removed[a.ReplyTo]:
				orphans = append(orphans, a.MessageID)
			}
		}
		if err := sleep(ctx, x.pace); err != nil {
			return err
		}
	}
	if len(orphans) == 0 {
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := x.src.DeleteMessages(dctx, orphans); err != nil {
		x.log.Warn("cannot delete old subtitle archives", "err", err)
		return nil
	}
	for _, id := range orphans {
		if err := x.cat.DeleteAttachment(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// Rewrite restores missing .strm files and applies a changed gateway URL or token.
func (x *Indexer) Rewrite(ctx context.Context) error {
	all, err := x.cat.All(ctx)
	if err != nil {
		return err
	}
	for _, f := range all {
		if strings.HasPrefix(f.RelPath, "Music/") || !strings.HasSuffix(f.RelPath, ".strm") {
			continue
		}
		if _, err := x.lib.WriteStrm(f.RelPath, f.MessageID); err != nil {
			return fmt.Errorf("write %s: %w", f.RelPath, err)
		}
	}
	return nil
}

func (x *Indexer) add(ctx context.Context, f media.File) error {
	if x.personal {
		return x.addHome(ctx, f)
	}
	ok, err := x.allowed(ctx, f)
	if err != nil {
		return err
	}
	if !ok {
		return errSkip
	}
	if naming.Section(f.FileName, f.Caption, f.MIME) == naming.SectionMusic {
		return x.addMusic(ctx, f)
	}
	if naming.HomeTitle(f.Caption) != "" {
		return x.addHome(ctx, f)
	}
	if f.Kept, err = x.cat.DocKept(ctx, f.DocID); err != nil {
		return err
	}
	if skip, err := x.qualitySkip(ctx, &f); err != nil {
		return err
	} else if skip {
		x.log.Info("skipped quality", "message", f.MessageID, "file", f.FileName)
		return errSkip
	}
	p := naming.Parse(f.FileName, f.Caption)
	// A file a person picked for a film joins that film, whatever its name says.
	picked, folder, err := x.cat.PickedDoc(ctx, f.DocID)
	if err != nil {
		return err
	}
	if picked > 0 {
		p.AsFilm(picked)
	}
	relPath := func(suffix string) string {
		if folder != "" {
			return p.InFolder(folder, suffix)
		}
		return p.RelPath(f.MessageID, suffix)
	}
	fromTitle := 0
	if !p.Matchable() {
		id, ok, err := x.identify(ctx, p)
		if err != nil {
			return err
		}
		if !ok && !x.keepUnmatched {
			x.log.Info("skipped unidentified", "message", f.MessageID, "file", f.FileName, "title", p.Title)
			return errSkip
		}
		// The folder name stays without the id, so a later correction does not move the item.
		fromTitle = id
	}
	tmdb, episode := p.ID(), p.Episode
	if fromTitle > 0 {
		tmdb = fromTitle
	}
	if !f.Kept && x.wrongCountry(ctx, f, tmdb, episode) {
		return errSkip
	}
	rel := relPath("")
	taken, err := x.cat.PathTaken(ctx, rel, f.MessageID)
	if err != nil {
		return err
	}
	if taken {
		rel = relPath("tg" + strconv.Itoa(f.MessageID))
	}
	f.RelPath = rel
	if err := x.put(ctx, f); err != nil {
		return err
	}
	if _, err := x.lib.WriteStrm(rel, f.MessageID); err != nil {
		return err
	}
	x.wrote(ctx)
	if fromTitle > 0 {
		if err := x.lib.WriteTMDBSidecar(f.RelPath, fromTitle); err != nil {
			x.log.Warn("cannot write TMDB id", "message", f.MessageID, "err", err)
		} else {
			x.log.Info("title identified", "message", f.MessageID, "title", p.Title, "tmdb", fromTitle)
		}
	}
	x.log.Info("file added", "message", f.MessageID, "path", rel)
	return nil
}

// put stores a file and says so when it was not there before.
func (x *Indexer) put(ctx context.Context, f media.File) error {
	_, err := x.cat.Get(ctx, f.MessageID)
	fresh := errors.Is(err, catalog.ErrNotFound)
	if err != nil && !fresh {
		return err
	}
	if err := x.cat.Put(ctx, f); err != nil {
		return err
	}
	if fresh {
		x.Events.Publish(events.Event{Name: events.FileAdded, File: f})
	}
	return nil
}

// allowed decides whether a message may be in the library. With the shared library off, every
// file may, as it always was. With it on, a video needs a library line that verifies: a raw file
// is the intake's to finish, and only its signed post is indexed. Music has no such line and is
// kept for mirrors.
func (x *Indexer) allowed(ctx context.Context, f media.File) (bool, error) {
	x.fmu.RLock()
	signed := x.signed
	x.fmu.RUnlock()
	if signed.Allow == nil {
		return true, nil
	}
	if _, ok := sign.ParseCaption(f.Caption); !ok {
		return naming.Section(f.FileName, f.Caption, f.MIME) == naming.SectionMusic || naming.HomeTitle(f.Caption) != "", nil
	}
	return signed.Allow(ctx, f)
}

// signedOn reports that the shared-library mode is on.
func (x *Indexer) signedOn() bool {
	x.fmu.RLock()
	defer x.fmu.RUnlock()
	return x.signed.Allow != nil
}

// RefreshStatus reads again the posts that are not ready yet, so the catalog sees "ready" soon
// after a bot writes it. A mirror copies a post only when the catalog says it is ready. A caption
// that no longer verifies is ignored.
func (x *Indexer) RefreshStatus(ctx context.Context) error {
	if !x.signedOn() {
		return nil
	}
	all, err := x.cat.All(ctx)
	if err != nil {
		return err
	}
	var pending []media.File
	for _, f := range all {
		if _, ok := sign.ParseCaption(f.Caption); ok && !sign.IsReady(f.Caption) {
			pending = append(pending, f)
		}
	}
	for start := 0; start < len(pending); start += batchSize {
		batch := pending[start:min(start+batchSize, len(pending))]
		ids := make([]int, len(batch))
		for i, f := range batch {
			ids[i] = f.MessageID
		}
		msgs, err := x.lookup(ctx, ids)
		if err != nil {
			return err
		}
		byID := make(map[int]media.Message, len(msgs))
		for _, m := range msgs {
			byID[m.ID] = m
		}
		for _, f := range batch {
			m := byID[f.MessageID]
			if m.File == nil || m.File.Caption == f.Caption {
				continue
			}
			ok, err := x.allowed(ctx, *m.File)
			if err != nil || !ok {
				continue
			}
			if err := x.cat.SetCaption(ctx, f.MessageID, m.File.Caption); err != nil {
				return err
			}
		}
		if err := sleep(ctx, x.pace); err != nil {
			return err
		}
	}
	return nil
}

// addHome keeps a personal video or photo. A photo is stored itself, because Jellyfin reads an
// image file and not a stream pointer. A video is a .strm aimed at the personal channel.
func (x *Indexer) addHome(ctx context.Context, f media.File) error {
	if isImage(f) {
		return x.addHomeImage(ctx, f)
	}
	rel := homePath(f, ".strm")
	taken, err := x.cat.PathTaken(ctx, rel, f.MessageID)
	if err != nil {
		return err
	}
	if taken {
		rel = homePath(f, " tg"+strconv.Itoa(f.MessageID)+".strm")
	}
	f.RelPath = rel
	if err := x.put(ctx, f); err != nil {
		return err
	}
	if _, err := x.lib.WriteStrm(rel, f.MessageID); err != nil {
		return err
	}
	x.wrote(ctx)
	x.log.Info("home video added", "message", f.MessageID, "path", rel)
	return nil
}

func (x *Indexer) addHomeImage(ctx context.Context, f media.File) error {
	dl, ok := x.src.(Downloader)
	if !ok {
		return fmt.Errorf("cannot save photo %d", f.MessageID)
	}
	data, err := dl.Download(ctx, f.MessageID, f.DocID, f.Size)
	if err != nil {
		return err
	}
	ext := strings.ToLower(path.Ext(f.FileName))
	if ext == "" {
		ext = ".jpg"
	}
	rel := homePath(f, ext)
	f.RelPath = rel
	if err := x.put(ctx, f); err != nil {
		return err
	}
	if err := x.lib.WriteBytes(rel, data); err != nil {
		return err
	}
	x.log.Info("home photo added", "message", f.MessageID, "path", rel)
	return nil
}

func homePath(f media.File, tail string) string {
	stem := naming.HomeTitle(f.Caption)
	if stem == "" {
		stem = strings.TrimSuffix(f.FileName, path.Ext(f.FileName))
	}
	stem = naming.Sanitize(stem)
	if stem == "" {
		stem = "Item"
	}
	if !strings.HasPrefix(tail, " ") && !strings.HasPrefix(tail, ".") {
		tail = " " + tail
	}
	return path.Join("Home", stem+" tg"+strconv.Itoa(f.MessageID)+tail)
}

func isImage(f media.File) bool {
	if strings.HasPrefix(strings.ToLower(f.MIME), "image/") {
		return true
	}
	switch strings.ToLower(path.Ext(f.FileName)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".heif", ".tif", ".tiff", ".bmp":
		return true
	}
	return false
}

// addMusic keeps a song in the catalog so a mirror can copy it, and out of the film library.
func (x *Indexer) addMusic(ctx context.Context, f media.File) error {
	stem := strings.TrimSpace(strings.TrimSuffix(f.FileName, path.Ext(f.FileName)))
	if stem == "" {
		stem = "Audio"
	}
	f.RelPath = path.Join("Music", naming.Sanitize(stem)+" tg"+strconv.Itoa(f.MessageID)+".strm")
	if err := x.put(ctx, f); err != nil {
		return err
	}
	if err := x.cat.MarkProbed(ctx, f.MessageID, time.Now()); err != nil {
		return err
	}
	if err := x.cat.SetSubtitleOutcome(ctx, f.MessageID, "music"); err != nil {
		return err
	}
	if err := x.cat.SetExtractState(ctx, f.MessageID, media.ExtractNone); err != nil {
		return err
	}
	x.log.Info("music added", "message", f.MessageID, "path", f.RelPath)
	return nil
}

// refreshSidecars follows an edited name or caption. A title that gained a year or id drops its
// local metadata. A title that still cannot be identified leaves the library.
func (x *Indexer) refreshSidecars(ctx context.Context, f media.File) {
	if x.personal || strings.HasPrefix(f.RelPath, "Music/") || strings.HasPrefix(f.RelPath, "Home/") {
		return
	}
	if picked, err := x.isPicked(ctx, f); err != nil {
		x.log.Warn("cannot read a picked file", "message", f.MessageID, "err", err)
		return
	} else if picked {
		return
	}
	p := naming.Parse(f.FileName, f.Caption)
	if p.Episode || p.SeriesOnly {
		return
	}
	if p.Matchable() {
		if err := x.lib.RemoveUnmatchedSidecars(f.RelPath); err != nil {
			x.log.Warn("cannot remove local metadata", "message", f.MessageID, "err", err)
		}
		return
	}
	id, ok, err := x.identify(ctx, p)
	if err != nil {
		x.log.Warn("cannot look up title", "message", f.MessageID, "err", err)
		return
	}
	if ok {
		if err := x.lib.WriteTMDBSidecar(f.RelPath, id); err != nil {
			x.log.Warn("cannot write TMDB id", "message", f.MessageID, "err", err)
		}
		return
	}
	if x.keepUnmatched {
		return
	}
	if err := x.remove(ctx, f); err != nil {
		x.log.Warn("cannot drop unidentified file", "message", f.MessageID, "err", err)
		return
	}
	x.log.Info("removed unidentified", "message", f.MessageID, "title", p.Title)
}

// isPicked reports a file a person picked for a film. Its name need not say which film, so it is
// not judged by its name again.
func (x *Indexer) isPicked(ctx context.Context, f media.File) (bool, error) {
	tmdb, _, err := x.cat.PickedDoc(ctx, f.DocID)
	return tmdb > 0, err
}

func (x *Indexer) identify(ctx context.Context, p naming.Parsed) (int, bool, error) {
	if x.ident == nil || p.Episode || p.SeriesOnly || p.Title == "" {
		return 0, false, nil
	}
	x.mu.Lock()
	id, seen := x.known[p.Title]
	x.mu.Unlock()
	if seen {
		return id, id > 0, nil
	}
	tctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	id, ok, err := x.ident.Movie(tctx, p.Title)
	if err != nil {
		x.log.Warn("cannot look up title", "title", p.Title, "err", err)
		return 0, false, err // not cached, so the next pass tries again
	}
	if !ok {
		id = 0
	}
	x.mu.Lock()
	if x.known == nil {
		x.known = map[string]int{}
	}
	x.known[p.Title] = id
	x.mu.Unlock()
	return id, id > 0, nil
}

// Identify looks up movies already in the catalog without a year or id. A title that names one
// TMDB entry is linked, and the folder name stays so watch state stays. A title that does not
// is removed, so it never sits in the film list. It returns the files that gained a TMDB id.
func (x *Indexer) Identify(ctx context.Context) ([]media.File, error) {
	if x.personal || (x.keepUnmatched && x.ident == nil) {
		return nil, nil
	}
	all, err := x.cat.All(ctx)
	if err != nil {
		return nil, err
	}
	var changed []media.File
	for _, f := range all {
		p := naming.Parse(f.FileName, f.Caption)
		if strings.HasPrefix(f.RelPath, "Music/") || strings.HasPrefix(f.RelPath, "Home/") || p.Matchable() || p.Episode || p.SeriesOnly || x.lib.HasTMDBSidecar(f.RelPath) {
			continue
		}
		if picked, err := x.isPicked(ctx, f); err != nil {
			return changed, err
		} else if picked {
			continue
		}
		if x.ident != nil {
			id, ok, err := x.identify(ctx, p)
			if err != nil {
				continue
			}
			if ok {
				if err := x.lib.WriteTMDBSidecar(f.RelPath, id); err != nil {
					return changed, err
				}
				x.log.Info("title identified", "message", f.MessageID, "title", p.Title, "tmdb", id)
				changed = append(changed, f)
				continue
			}
		}
		if x.keepUnmatched {
			continue
		}
		if err := x.remove(ctx, f); err != nil {
			return changed, err
		}
		x.log.Info("removed unidentified", "message", f.MessageID, "title", p.Title, "file", f.FileName)
	}
	return changed, nil
}

func (x *Indexer) isRequested(ctx context.Context, tmdb int, episode bool) (bool, error) {
	if x.requested == nil || tmdb <= 0 {
		return false, nil
	}
	return x.requested(ctx, tmdb, episode)
}

// wrongCountry reports that a new file belongs to an excluded country and nobody asked for it.
// A lookup that fails lets the file in.
func (x *Indexer) wrongCountry(ctx context.Context, f media.File, tmdb int, episode bool) bool {
	unwanted, err := x.unwanted(ctx, tmdb, episode)
	if err != nil {
		x.log.Warn("cannot apply the country rule", "message", f.MessageID, "tmdb", tmdb, "err", err)
		return false
	}
	if unwanted {
		x.log.Info("skipped excluded country", "message", f.MessageID, "tmdb", tmdb, "file", f.FileName)
	}
	return unwanted
}

// unwanted reports that a title's country is excluded and that nobody asked for the title.
func (x *Indexer) unwanted(ctx context.Context, tmdb int, episode bool) (bool, error) {
	blocked, err := x.countryBlocked(ctx, tmdb, episode)
	if err != nil {
		return false, fmt.Errorf("read the country: %w", err)
	}
	if !blocked {
		return false, nil
	}
	asked, err := x.isRequested(ctx, tmdb, episode)
	if err != nil {
		return false, fmt.Errorf("read who asked for it: %w", err)
	}
	return !asked, nil
}

// countryBlocked reports that this title's country is excluded. Unknown and unset filters pass.
func (x *Indexer) countryBlocked(ctx context.Context, tmdb int, episode bool) (bool, error) {
	if tmdb <= 0 || !x.hasCountryRule() {
		return false, nil
	}
	origin, err := x.origin(ctx, tmdb, episode)
	if err != nil {
		return false, err
	}
	return autofilter.Load(x.countryEnv).BlocksCountry(origin), nil
}

func (x *Indexer) hasCountryRule() bool {
	return !x.personal && x.origin != nil && x.countryEnv != "" && !autofilter.Load(x.countryEnv).Countries.Empty()
}

// qualitySkip reports that this file is outside the sizes chosen in the settings file. A picture
// size that had to be measured is kept on f.
func (x *Indexer) qualitySkip(ctx context.Context, f *media.File) (bool, error) {
	if x.personal || x.settings == "" {
		return false, nil
	}
	src, _ := x.src.(indexqual.BlockReader)
	got, err := indexqual.Load(x.settings).Decide(ctx, src, f)
	if err != nil {
		return false, err
	}
	if got.Measured && f.Width > 0 {
		x.log.Info("measured picture", "message", f.MessageID, "file", f.FileName, "width", f.Width, "height", f.Height)
	}
	return got.Skip, nil
}

// syncQuality drops sizes that are no longer wanted and, when the list changes, walks the
// channel again so a wider list can pick up posts that were left out.
func (x *Indexer) syncQuality(ctx context.Context) error {
	if x.personal || x.settings == "" {
		return nil
	}
	sel := indexqual.Load(x.settings)
	if err := x.rewindQuality(ctx, sel.Key()); err != nil {
		return err
	}
	if err := x.markPixels(ctx, !sel.All()); err != nil {
		return err
	}
	if sel.All() {
		return nil
	}
	all, err := x.cat.All(ctx)
	if err != nil {
		return err
	}
	for _, f := range all {
		if strings.HasPrefix(f.RelPath, "Music/") || strings.HasPrefix(f.RelPath, "Home/") {
			continue
		}
		if f.Kept || sel.AllowsSize(f.FileName, f.Caption, f.Width, f.Height) {
			continue
		}
		if err := x.remove(ctx, f); err != nil {
			return err
		}
		x.log.Info("removed quality", "message", f.MessageID, "file", f.FileName)
	}
	return nil
}

// rewindQuality moves the backfill mark when the size list changes, so older posts are read again.
// A library that has never stored a choice is treated as "all", and is not walked again for that.
func (x *Indexer) rewindQuality(ctx context.Context, key string) error {
	const stateKey = "index.qualities"
	stored, err := x.cat.StateValue(ctx, stateKey)
	if err != nil {
		return err
	}
	prev := stored
	if prev == "" {
		prev = "all"
	}
	if prev == key {
		if stored == key {
			return nil
		}
		return x.cat.SetStateValue(ctx, stateKey, key)
	}
	high, err := x.cat.StateValue(ctx, "scan.main.high")
	if err != nil {
		return err
	}
	if n, err := strconv.Atoi(high); err == nil && n > 0 {
		if err := x.cat.SetStateValue(ctx, "scan.main.low", strconv.Itoa(n+1)); err != nil {
			return err
		}
		x.log.Info("index quality changed, reading the channel again", "from", prev, "to", key)
	}
	return x.cat.SetStateValue(ctx, stateKey, key)
}

// markPixels rewinds once, so posts that were skipped for having no size in the name are
// measured. A library that keeps every size is not walked again for that.
func (x *Indexer) markPixels(ctx context.Context, rewind bool) error {
	const key = "index.quality.pixels"
	stored, err := x.cat.StateValue(ctx, key)
	if err != nil {
		return err
	}
	if stored == "1" {
		return nil
	}
	if rewind {
		high, err := x.cat.StateValue(ctx, "scan.main.high")
		if err != nil {
			return err
		}
		if n, err := strconv.Atoi(high); err == nil && n > 0 {
			if err := x.cat.SetStateValue(ctx, "scan.main.low", strconv.Itoa(n+1)); err != nil {
				return err
			}
			x.log.Info("measuring picture size, reading the channel again")
		}
	}
	return x.cat.SetStateValue(ctx, key, "1")
}

// dropExcluded removes titles already in the catalog whose country is now excluded.
func (x *Indexer) dropExcluded(ctx context.Context) error {
	if x.KeepListed {
		return nil
	}
	titles, _, err := x.Excluded(ctx)
	if err != nil {
		return err
	}
	for _, t := range titles {
		if err := x.removeTitle(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

func (x *Indexer) remove(ctx context.Context, f media.File) error {
	if err := x.lib.Remove(f.RelPath); err != nil {
		return err
	}
	if err := x.cat.Delete(ctx, f.MessageID); err != nil {
		return err
	}
	if err := x.blocks.RemoveDoc(f.DocID); err != nil {
		return err
	}
	if x.OnLibraryChange != nil {
		x.OnLibraryChange(ctx)
	}
	return nil
}

func (x *Indexer) lookup(ctx context.Context, ids []int) ([]media.Message, error) {
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return x.src.Messages(cctx, ids)
}

func idRange(start, n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = start + i
	}
	return ids
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
