package tgsearch

import (
	"context"
	"slices"
	"sort"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tguser"
)

const channelBudget = 15

// seriesHits is how many files of one channel a series search reads. The newest hits are episodes
// already held, so a small number would never reach the older ones.
// shortcut: raise it when one channel holds more files of one series.
const seriesHits = 1000

// channelSearch is the signed-in account, or the hashtag index wrapper around it.
type channelSearch interface {
	SearchChannel(ctx context.Context, ref tguser.SourceRef, query string, limit int) ([]tguser.SearchHit, error)
	SearchPosts(ctx context.Context, ref tguser.SourceRef, query string, limit int) ([]tguser.TextPost, error)
}

// searchDirect looks through the direct file channels for one title. A film stops at the first
// file the title check and the size check both accept. A series goes on to the copy cap.
func (s *Service) searchDirect(ctx context.Context, q Query, searches, copied *int) (found int, stop, have bool) {
	// Films always. A Seerr request also, including a series: a channel search is cheap.
	if (!q.Movie && !q.Request) || s.Lists == nil || copied == nil || *copied >= 3 {
		return 0, false, false
	}
	finder, ok := s.TG.(channelSearch)
	if !ok {
		return 0, false, false
	}
	texts := searchTexts(q)
	if len(texts) == 0 {
		return 0, false, false
	}
	channels, err := s.directChannels(ctx)
	if err != nil {
		s.warn("list direct channels", err)
		return 0, false, false
	}
	limit := 20
	if !q.Movie {
		limit = seriesHits
	}
	// A series goes on past episodes it holds, and says so only when nothing new turned up.
	held, before := false, *copied
	// Several search texts return the same post. It is tried once.
	looked := map[string]bool{}
	used := 0
	for _, src := range channels {
		if used >= channelBudget || *copied >= 3 {
			break
		}
		ref := tguser.SourceRef{ChannelID: src.ChannelID, Username: src.Username}
		for _, text := range texts {
			if used >= channelBudget {
				break
			}
			if !q.Request && !s.gap(ctx, searches) {
				return found, true, false
			}
			used++
			hits, err := finder.SearchChannel(ctx, ref, text, limit)
			if err != nil {
				// One unreadable channel must not end a series search. An outage also fails the
				// hashtag step, which stops the pass there.
				flood := s.flooded(err)
				if flood || q.Movie || ctx.Err() != nil {
					if !flood {
						s.searchFailed(err)
					}
					return found, true, false
				}
				s.warn("search direct channel", err)
				break
			}
			found += len(hits)
			hits = slices.DeleteFunc(slices.Clone(hits), func(h tguser.SearchHit) bool {
				old := looked[hitKey(h)]
				looked[hitKey(h)] = true
				return old
			})
			switch s.takeFile(ctx, q, hits, copied) {
			case takeCopied:
				if q.Movie || *copied >= 3 {
					return found, false, false
				}
			case takeHave:
				if q.Movie {
					return found, false, true
				}
				held = true
			case takeStop:
				return found, true, false
			}
		}
	}
	return found, false, held && *copied == before
}

const (
	takeNone = iota
	takeCopied
	takeHave
	takeStop
)

func (s *Service) directChannels(ctx context.Context) ([]catalog.Source, error) {
	all, err := s.Lists.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var on []catalog.Source
	for _, src := range all {
		if !s.copiable(src) {
			continue
		}
		if s.getTrust(catalog.TrustChannel, channelKey(src.ChannelID)).Denied {
			continue
		}
		on = append(on, src)
	}
	sort.SliceStable(on, func(i, j int) bool {
		pi := s.getTrust(catalog.TrustChannel, channelKey(on[i].ChannelID)).Points
		pj := s.getTrust(catalog.TrustChannel, channelKey(on[j].ChannelID)).Points
		if pi != pj {
			return pi > pj
		}
		return on[i].ID < on[j].ID
	})
	return on, nil
}

// copiable reports a direct channel that files can be copied from.
func (s *Service) copiable(src catalog.Source) bool {
	return src.Enabled && !src.NoForwards && src.ChannelID != 0 && src.ChannelID != s.LibraryChannel
}

// takeFile copies the first film hit, or every missing episode up to the copy cap, that matches the
// title and passes the file check.
func (s *Service) takeFile(ctx context.Context, q Query, hits []tguser.SearchHit, copied *int) int {
	maxTries := s.Limits.withDefaults().MaxCopyTries
	result := takeNone
	others, example := 0, ""
	defer func() {
		// Without this line a request shows hits and copies nothing, with no reason.
		if others > 0 && q.Request && s.Log != nil {
			s.Log.Info("files did not match the title", "tmdb", q.TMDB, "count", others, "example", example)
		}
	}()
	for _, hit := range hits {
		if hit.NoForward || hit.MessageID == 0 || hit.ChannelID == 0 || hit.ChannelID == s.LibraryChannel {
			continue
		}
		if ok, _ := MatchTitle(q, hit); !ok {
			others, example = others+1, hit.Name
			continue
		}
		tag := q.Text()
		if !q.Movie {
			if tag = episodeTag(q, hit); tag == "" || !q.wants(tag) {
				continue
			}
		}
		st, _ := s.seenState(ctx, tag)
		held := st == catalog.SeenDone
		// Before the refusals: a file the library dropped for its size is reported as that.
		if !held && s.leftOut(hit) {
			continue
		}
		if s.refused(ctx, hit.DocID) || s.refusedTooOften(ctx, tag) {
			continue
		}
		if held && q.Had != nil && !s.onItsWay(ctx, tag) {
			// The library lacks it, so an earlier copy may have left the channel. Only a person who
			// asks again brings it back.
			ready, err := s.TG.InReady(ctx, tag)
			if err != nil {
				s.searchFailed(err)
				return takeStop
			}
			if !ready {
				continue
			}
		}
		if !held {
			ready, err := s.TG.InReady(ctx, tag)
			if err != nil {
				s.searchFailed(err)
				return takeStop
			}
			if ready {
				s.markSeen(ctx, tag, catalog.SeenDone)
				held = true
			}
		}
		if held {
			if q.Movie {
				return takeHave
			}
			if result == takeNone {
				result = takeHave
			}
			continue
		}
		if !q.Movie && s.gaveUp(ctx, hit, maxTries) {
			continue
		}
		if ok, reason := checkFile(q, hit, hit.Duration, s.Verify); !ok {
			if s.Log != nil {
				s.Log.Info("rejected a file found on Telegram", "tag", tag, "channel", hit.ChannelID, "why", reason)
			}
			continue
		}
		s.noteCopy(ctx, q, tag, hit.DocID)
		err := s.TG.Copy(ctx, tguser.SourceRef{ChannelID: hit.ChannelID, AccessHash: hit.AccessHash}, s.withSubtitle(ctx, hit))
		if err != nil {
			if s.flooded(err) {
				return takeStop
			}
			s.warn("copy "+tag, err)
			s.markSeen(ctx, hitKey(hit), catalog.SeenTried)
			continue
		}
		s.markSeen(ctx, tag, catalog.SeenDone)
		*copied++
		s.scanLibrary()
		if s.Log != nil {
			s.Log.Info("copied a file found on Telegram", "tag", tag, "channel", hit.ChannelID)
		}
		result = takeCopied
		if q.Movie || *copied >= 3 {
			break
		}
	}
	return result
}

// episodeTag is the hashtag of the episode a hit holds, without a language suffix. It is "" when
// neither the hashtag nor the name says which episode it is.
func episodeTag(q Query, hit tguser.SearchHit) string {
	if tag := tagOf(q, hit.Caption); tag != "" {
		return naming.BaseTag(tag)
	}
	p := naming.Parse(hit.Name, hit.Caption)
	if !p.Episode || p.Number <= 0 {
		return ""
	}
	return naming.TagWith(true, q.TMDB, p.Season, p.Number, "", "")
}
