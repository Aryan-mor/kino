// Package subtitles decides how a video gets subtitles in the user's language without Jellyfin
// extracting them, because extraction makes ffmpeg read the whole file from Telegram.
//
// Subtitles are treated as metadata: the tracks of a file are identified from its first bytes,
// and online subtitles are fetched only when the file has nothing usable.
package subtitles

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/lang"
)

// Outcome values stored in the catalog. A file with any of them is not checked again.
const (
	OutcomeEmbedded   = "embedded"   // the file has a subtitle track in the language
	OutcomeHardSub    = "hardsub"    // subtitles are burned into the picture
	OutcomeAudio      = "audio"      // the file has audio in the language
	OutcomeTitle      = "title"      // the title is written in the script of the language
	OutcomeOnline     = "online"     // an online subtitle was added
	OutcomeTelegram   = "telegram"   // a subtitle with the same hashtag and quality was added
	OutcomeTranslated = "translated" // an English subtitle was translated into the user's language
	OutcomeNotFound   = "not-found"  // nothing suitable exists online
	OutcomeDisabled   = "disabled"   // online lookups are off or do not cover the language
	OutcomeHollow     = "hollow"     // a nearly empty track in the language was replaced
	OutcomeChannel    = "channel"    // a subtitle file from the channel was added
	OutcomeKept       = "kept"       // a subtitle in the language is beside the video already
)

var (
	reHardSub = regexp.MustCompile(`(?i)hard[\s._-]*sub|\bhdts\b|\bhdcam\b`)
	// These words name a Persian burn-in specifically, so they say nothing to anyone else.
	rePersianHardSub = regexp.MustCompile(`هارد[\s_\x{200c}-]*ساب|چسبیده`)
)

// LooksHardSub reads the release tokens of a file name or caption. Without one, a file counts as
// not hardsubbed, because most releases are not.
func LooksHardSub(text, code string) bool {
	text = strings.NewReplacer(".", " ", "_", " ").Replace(text)
	return reHardSub.MatchString(text) || (code == "fa" && rePersianHardSub.MatchString(text))
}

// Decision is what to do about one video.
type Decision struct {
	Outcome string
	Fetch   bool
}

// Input is what a decision is based on.
type Input struct {
	Language string
	Tracks   []Track
	Sniffed  bool
	FileName string
	Caption  string
	Title    string
	Online   bool
}

// Decide applies the rule in order. Anything already readable or audible in the language stops
// the search, so a second subtitle is never stacked on top of it.
func Decide(in Input) Decision {
	switch {
	case HasTrack(in.Tracks, "subtitle", in.Language) || in.Sniffed:
		return Decision{Outcome: OutcomeEmbedded}
	case LooksHardSub(in.FileName+" "+in.Caption, in.Language):
		return Decision{Outcome: OutcomeHardSub}
	case HasTrack(in.Tracks, "audio", in.Language):
		return Decision{Outcome: OutcomeAudio}
	case lang.TitleInScript(in.Language, in.Title):
		return Decision{Outcome: OutcomeTitle}
	case !in.Online:
		return Decision{Outcome: OutcomeDisabled}
	}
	return Decision{Fetch: true}
}

// Meta is what the media server knows about a video.
type Meta struct {
	MessageID int
	IMDb      string
	Title     string
	Year      int
	Season    int
	Episode   int
	FileName  string
	Caption   string
	URL       string
	// BeginPin marks reads as worth keeping until the returned function is called. Only the
	// header is pinned, because Jellyfin reads it again. A language sample is used once.
	BeginPin func() (end func())
	// TMDB is the film id, or the series id for an episode. Zero means it is not known.
	TMDB int
	// Quality is the picture size, such as 1080p. Empty means it is not known.
	Quality string
	// Size is the size of the video in bytes.
	Size int64
	// NoTranslation leaves a video without a subtitle when none was found.
	NoTranslation bool
	// Have lists the languages a player is offered already. ResolveAll does not look for them.
	Have []string
	// Sampled reports that an earlier check found none of the languages in a sample of the text, so the
	// sample is not read again.
	Sampled bool
	// English returns an English subtitle that came with the video, as .srt, or an empty text. It is
	// translated before one from the internet, because its times fit. Nil means there is none.
	English func(ctx context.Context) string
}

// ErrLimited means a provider has a limit that is used up for now. The search is not over then: neither
// a translation nor "not-found" may take the place of what the provider could have.
var ErrLimited = errors.New("limit reached")

// QuotaError is an ErrLimited of a daily quota that is back at Until. It concerns only the videos that
// provider has something for, so other work need not wait for it.
type QuotaError struct {
	Provider string
	Until    time.Time
}

func (e *QuotaError) Error() string { return e.Provider + ": " + ErrLimited.Error() }

// Is makes a QuotaError an ErrLimited.
func (e *QuotaError) Is(target error) bool { return target == ErrLimited }

// SharedLimit reports that err holds a limit the lookups of other videos would run into as well, which a
// daily quota alone does not.
func SharedLimit(err error) bool {
	if err == ErrLimited {
		return true
	}
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(e.Unwrap(), SharedLimit)
	case interface{ Unwrap() error }:
		return SharedLimit(e.Unwrap())
	}
	return false
}

// QuotaOnly reports that err holds nothing but used-up daily quotas, and when the last of them is back.
func QuotaOnly(err error) (time.Time, bool) {
	switch e := err.(type) {
	case *QuotaError:
		return e.Until, true
	case interface{ Unwrap() []error }:
		var until time.Time
		for _, inner := range e.Unwrap() {
			t, ok := QuotaOnly(inner)
			if !ok {
				return time.Time{}, false
			}
			if t.After(until) {
				until = t
			}
		}
		return until, !until.IsZero()
	case interface{ Unwrap() error }:
		return QuotaOnly(e.Unwrap())
	}
	return time.Time{}, false
}

// Result is the outcome for one video. Text is set only for OutcomeOnline.
type Result struct {
	Language string
	Outcome  string
	Text     string
	Format   string // "srt" or "ass"
	// Machine is a machine translation, made here or shared by another installation.
	Machine bool
}

// LocalSource finds subtitle files the user already has.
type LocalSource interface {
	Lookup(ctx context.Context, m Meta) (*SubFile, error)
}

// Resolver runs the whole decision for one video.
type Resolver struct {
	Tools    Tools
	Language string      // normalized code of the user's language
	Provider Provider    // nil turns online lookups off
	Local    LocalSource // nil skips subtitle files in the channel
	// Saved reports that this title is a Jellyfin favorite or a Seerr watchlist entry.
	// Nil means no title is saved, so SubDL, Telegram and translation stay off.
	Saved func(context.Context, Meta) bool
	// Remote looks for a subtitle already posted under the title's hashtag.
	Remote RemoteSource
	// Shared holds the subtitles other installations posted. Nil leaves it out.
	Shared SharedSource
	// SubDL is the keyed provider. Nil leaves it out.
	SubDL *SubDL
	// OpenSubtitles is a keyed provider that also knows a video by its bytes. Nil leaves it out.
	OpenSubtitles *OpenSubtitles
	// English is a subtitle source used only as input for translation.
	English Provider
	// Gemini translates an English subtitle when the user's language was not found.
	Gemini *Gemini
}

// FindReplacement looks for a subtitle outside the video file: first the user's own files, then
// online. It returns nil when nothing fits.
func (r *Resolver) FindReplacement(ctx context.Context, m Meta, seconds int) (*SubFile, error) {
	file, _, err := r.find(ctx, m, seconds)
	return file, err
}

func (r *Resolver) find(ctx context.Context, m Meta, seconds int) (*SubFile, string, error) {
	if r.Local != nil {
		file, err := r.Local.Lookup(ctx, m)
		if err != nil {
			return nil, "", err
		}
		if file != nil && fitsRuntime(*file, seconds) {
			return file, OutcomeChannel, nil
		}
	}
	q := Query{
		IMDb: m.IMDb, Title: m.Title, Year: m.Year, Season: m.Season, Episode: m.Episode, FileName: m.FileName,
		Seconds: seconds,
	}
	// A person's subtitle another installation posted costs no quota, so it comes before every site.
	if file := r.shared(ctx, m, seconds, false); file != nil {
		return file, OutcomeTelegram, nil
	}
	saved := r.saved(ctx, m)
	var limited error
	if saved {
		file, outcome, err := r.savedSources(ctx, m, q, seconds)
		if file != nil || ctx.Err() != nil {
			return file, outcome, err
		}
		limited = err
	}
	if r.Provider == nil {
		if limited != nil {
			return nil, "", limited
		}
		if file := r.shared(ctx, m, seconds, true); file != nil {
			return file, OutcomeTelegram, nil
		}
		if saved {
			return r.translate(ctx, m, q)
		}
		return nil, "", nil
	}
	file, err := Find(ctx, r.Provider, q)
	if file != nil {
		return file, OutcomeOnline, nil
	}
	if err != nil && ctx.Err() != nil {
		return nil, "", err
	}
	if saved && limited != nil {
		return nil, "", limited
	}
	// A site that failed may still have a person's subtitle, so the video is looked at again.
	if !saved && err != nil {
		return nil, OutcomeOnline, err
	}
	// A shared machine translation saves making one.
	if file := r.shared(ctx, m, seconds, true); file != nil {
		return file, OutcomeTelegram, nil
	}
	if !saved {
		return nil, OutcomeOnline, err
	}
	got, outcome, terr := r.translate(ctx, m, q)
	if got != nil || terr != nil {
		return got, outcome, terr
	}
	return nil, OutcomeOnline, err
}

func (r *Resolver) shared(ctx context.Context, m Meta, seconds int, machine bool) *SubFile {
	if r.Shared == nil || machine && m.NoTranslation {
		return nil
	}
	return r.Shared.Lookup(ctx, m, r.Language, machine, seconds)
}

func (r *Resolver) saved(ctx context.Context, m Meta) bool {
	return r != nil && r.Saved != nil && m.TMDB > 0 && r.Saved(ctx, m)
}

// savedSources tries a same-quality Telegram subtitle, then in the user's language what OpenSubtitles has
// for exactly this file, then SubDL, then what OpenSubtitles has for the title.
// sub-plus still runs after this, as it does for every other file. Of the errors only ErrLimited and the
// end of ctx are returned.
func (r *Resolver) savedSources(ctx context.Context, m Meta, q Query, seconds int) (*SubFile, string, error) {
	var limited error
	if r.Remote != nil {
		file, err := FindRemote(ctx, r.Remote, RemoteQuery{
			Episode: m.Season > 0 && m.Episode > 0, TMDB: m.TMDB, Season: m.Season, Number: m.Episode,
			Lang: r.Language, Quality: m.Quality, Seconds: seconds,
		})
		if err != nil && ctx.Err() != nil {
			return nil, "", err
		}
		if file != nil {
			return file, OutcomeTelegram, nil
		}
		limited = onlyLimited(err)
	}
	for _, lookup := range r.keyed(ctx, m, q, seconds) {
		file, err := lookup()
		if err != nil && ctx.Err() != nil {
			return nil, "", err
		}
		if file != nil {
			return file, OutcomeOnline, nil
		}
		limited = errors.Join(limited, onlyLimited(err))
	}
	return nil, "", limited
}

// keyed lists the lookups that need a key, the surest first. One without its provider finds nothing.
func (r *Resolver) keyed(ctx context.Context, m Meta, q Query, seconds int) []func() (*SubFile, error) {
	// titled is what OpenSubtitles has for the title, when it has nothing for exactly this file.
	var titled *openHit
	fetch := func(hit *openHit) (*SubFile, error) {
		if hit == nil {
			return nil, nil
		}
		return r.OpenSubtitles.fetch(ctx, hit, r.Language, seconds)
	}
	return []func() (*SubFile, error){
		func() (*SubFile, error) {
			if r.OpenSubtitles == nil {
				return nil, nil
			}
			exact, other, err := r.OpenSubtitles.search(ctx, m, q, r.Language)
			// One download for each lookup, because a day has only a few.
			if exact != nil {
				return fetch(exact)
			}
			titled = other
			return nil, err
		},
		func() (*SubFile, error) {
			return findTMDB(ctx, r.SubDL, m.TMDB, m.Season > 0 && m.Episode > 0, q, r.Language)
		},
		func() (*SubFile, error) { return fetch(titled) },
	}
}

func onlyLimited(err error) error {
	if errors.Is(err, ErrLimited) {
		return err
	}
	return nil
}

func (r *Resolver) translate(ctx context.Context, m Meta, q Query) (*SubFile, string, error) {
	if r.Gemini == nil || r.Language == "" || r.Language == "en" || m.NoTranslation {
		return nil, "", nil
	}
	source, err := r.english(ctx, m, q)
	if err != nil || source == "" {
		return nil, "", err
	}
	text, err := r.Gemini.Translate(ctx, source, r.Language)
	if err != nil {
		return nil, "", err
	}
	return &SubFile{Name: "translated.srt", Ext: ".srt", Text: text, Machine: true}, OutcomeTranslated, nil
}

// english returns the .srt a translation starts from, or an empty text.
func (r *Resolver) english(ctx context.Context, m Meta, q Query) (string, error) {
	if m.English != nil {
		if text := m.English(ctx); text != "" || ctx.Err() != nil {
			return text, ctx.Err()
		}
	}
	var limited error
	if r.SubDL != nil {
		episode := m.Season > 0 && m.Episode > 0
		file, err := findTMDB(ctx, r.SubDL, m.TMDB, episode, q, "en")
		if err != nil && ctx.Err() != nil {
			return "", err
		}
		if file != nil && file.Ext == ".srt" {
			return file.Text, nil
		}
		limited = onlyLimited(err)
	}
	if r.English != nil {
		file, err := Find(ctx, r.English, q)
		if err != nil && ctx.Err() != nil {
			return "", err
		}
		if file != nil && file.Ext == ".srt" {
			return file.Text, nil
		}
	}
	return "", limited
}

func findTMDB(ctx context.Context, c *SubDL, tmdb int, series bool, q Query, lang string) (*SubFile, error) {
	if c == nil || tmdb <= 0 {
		return nil, nil
	}
	packs, err := c.SearchTMDB(ctx, tmdb, series, q.Season, q.Episode, lang)
	if err != nil || len(packs) == 0 {
		return nil, err
	}
	ranked := rank(packs, q)
	var lastErr error
	for i, pack := range ranked {
		if i >= maxPackAttempts {
			break
		}
		files, err := c.Download(ctx, pack.Tag, lang)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, ErrLimited) {
				return nil, err
			}
			lastErr = err
			continue
		}
		var pick *SubFile
		if q.Season > 0 && q.Episode > 0 {
			pick = pickEpisode(files, q.Season, q.Episode)
		} else {
			pick = pickMovie(files, q.FileName)
		}
		if pick != nil && fitsRuntime(*pick, q.Seconds) {
			return pick, nil
		}
	}
	return nil, lastErr
}

// Resolve inspects a stream and finds a subtitle if one is needed.
func (r *Resolver) Resolve(ctx context.Context, m Meta) (Result, error) {
	end := func() {}
	if m.BeginPin != nil {
		end = m.BeginPin()
	}
	info, err := r.Tools.Inspect(ctx, m.URL)
	end()
	if err != nil {
		return Result{}, err
	}
	sniffed := false
	if !HasTrack(info.Tracks, "subtitle", r.Language) {
		// A failed sniff only means the tag stays as it is.
		found, _ := r.Tools.SniffLanguages(ctx, m.URL, []string{r.Language}, info.Tracks)
		sniffed = len(found) > 0
	}
	return r.resolve(ctx, m, info, sniffed)
}

// ResolveAll is Resolve for several languages of a video whose tracks are known. The languages that
// worked are returned together with the error of the others.
func ResolveAll(ctx context.Context, resolvers []*Resolver, m Meta, info Inspection) ([]Result, error) {
	var out []Result
	var open []*Resolver
	var unseen []string
	for _, r := range resolvers {
		if slices.Contains(m.Have, r.Language) {
			out = append(out, Result{Language: r.Language, Outcome: OutcomeKept})
			continue
		}
		open = append(open, r)
		if !HasTrack(info.Tracks, "subtitle", r.Language) {
			unseen = append(unseen, r.Language)
		}
	}
	var sniffed []string
	if len(unseen) > 0 && !m.Sampled {
		// A failed sniff only means the tags stay as they are.
		sniffed, _ = open[0].Tools.SniffLanguages(ctx, m.URL, unseen, info.Tracks)
	}
	var failed []error
	for _, r := range open {
		res, err := r.resolve(ctx, m, info, slices.Contains(sniffed, r.Language))
		if err != nil {
			failed = append(failed, err)
			continue
		}
		out = append(out, res)
	}
	return out, errors.Join(failed...)
}

func (r *Resolver) resolve(ctx context.Context, m Meta, info Inspection, sniffed bool) (Result, error) {
	saved := r.saved(ctx, m)
	extra := saved && (r.Remote != nil || r.SubDL != nil || r.OpenSubtitles != nil || r.Gemini != nil)
	d := Decide(Input{
		Language: r.Language, Tracks: info.Tracks, Sniffed: sniffed,
		FileName: m.FileName, Caption: m.Caption, Title: m.Title,
		Online: r.Provider != nil || r.Local != nil || extra,
	})
	if !d.Fetch {
		return Result{Language: r.Language, Outcome: d.Outcome}, nil
	}
	file, source, err := r.find(ctx, m, info.Seconds)
	if err != nil {
		return Result{}, err
	}
	if file == nil {
		return Result{Language: r.Language, Outcome: OutcomeNotFound}, nil
	}
	return Result{Language: r.Language, Outcome: source, Text: file.Text, Format: strings.TrimPrefix(file.Ext, "."), Machine: file.Machine}, nil
}
