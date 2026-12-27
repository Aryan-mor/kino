package tgsearch

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// pickTime bounds one listing. An account rests after each search, so channelBudget of them take
// about two minutes, and a person waits for the answer.
const pickTime = 3 * time.Minute

// ErrNoAccount means that no Telegram account can search.
var ErrNoAccount = errors.New("no Telegram account can search yet")

var errSlow = errors.New("Telegram was slow and not every channel was searched. Try again")

// Find lists the files on Telegram that are the film of q, also when the library holds one, so a
// person can pick another. It touches nothing of the search loop, so it is safe beside Run.
// News channels are not asked, because reading them opens bot links.
func (s *Service) Find(ctx context.Context, q Query) ([]tguser.SearchHit, error) {
	if s.TG == nil {
		return nil, ErrNoAccount
	}
	work, cancel := context.WithTimeout(ctx, pickTime)
	defer cancel()
	found := &picks{library: s.LibraryChannel, seen: map[string]bool{}}
	tagged, tagErr := s.TG.SearchHashtag(work, q.Text())
	for _, hit := range tagged {
		if tag := tagOf(q, hit.Caption); tag != "" && !s.denied(ctx, hit) && Verify(q, hit, tag, s.Verify).OK {
			found.add(hit)
		}
	}
	read, directErr := s.findDirect(work, q, found)
	switch {
	case len(found.hits) > 0:
		return found.hits, nil
	case work.Err() != nil && ctx.Err() == nil:
		return nil, errSlow
	// Nothing found is only true when some search answered.
	case tagErr == nil || read:
		return nil, nil
	default:
		return nil, errors.Join(tagErr, directErr)
	}
}

// findDirect asks the direct channels for the title: each for the full name first, then the other
// texts where nothing turned up. read reports that a channel answered.
func (s *Service) findDirect(ctx context.Context, q Query, found *picks) (read bool, failed error) {
	finder, ok := s.TG.(channelSearch)
	if !ok || s.Lists == nil {
		return false, nil
	}
	sources, err := s.trustedSources(ctx)
	if err != nil {
		return false, err
	}
	texts := searchTexts(q)
	// Few channels write IMDb ids, so the name goes first.
	if q.IMDb != "" && len(texts) > 1 {
		texts[0], texts[1] = texts[1], texts[0]
	}
	done, used := map[int64]bool{}, 0
	// shortcut: channelBudget searches, the most trusted channels first. Page the listing if the
	// wanted file is often in a channel further down.
	for _, text := range texts {
		for _, src := range sources {
			if used >= channelBudget || ctx.Err() != nil {
				return read, failed
			}
			if done[src.ChannelID] {
				continue
			}
			used++
			hits, err := finder.SearchChannel(ctx, tguser.SourceRef{ChannelID: src.ChannelID, Username: src.Username}, text, 20)
			if err != nil {
				s.warn("search direct channel", err)
				failed, done[src.ChannelID] = err, true
				continue
			}
			read = true
			done[src.ChannelID] = s.addTitled(q, hits, found)
		}
	}
	return read, failed
}

// trustedSources are the direct channels files can be copied from, the most trusted first. The
// trust is read from the store, not from the cache of the search loop.
func (s *Service) trustedSources(ctx context.Context) ([]catalog.Source, error) {
	all, err := s.Lists.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var trust map[string]catalog.Trust
	if s.Store != nil {
		if trust, err = s.Store.AllTrust(ctx, catalog.TrustChannel); err != nil {
			return nil, err
		}
	}
	of := func(src catalog.Source) catalog.Trust { return trust[channelKey(src.ChannelID)] }
	all = slices.DeleteFunc(all, func(src catalog.Source) bool { return !s.copiable(src) || of(src).Denied })
	slices.SortStableFunc(all, func(a, b catalog.Source) int { return cmp.Compare(of(b).Points, of(a).Points) })
	return all, nil
}

// addTitled keeps the hits that pass the title and file checks, and reports that there was one.
func (s *Service) addTitled(q Query, hits []tguser.SearchHit, found *picks) bool {
	matched := false
	for _, hit := range hits {
		if ok, _ := MatchTitle(q, hit); !ok {
			continue
		}
		if ok, _ := checkFile(q, hit, hit.Duration, s.Verify); !ok {
			continue
		}
		found.add(hit)
		matched = true
	}
	return matched
}

// Take copies a file a person picked into the library channel.
func (s *Service) Take(ctx context.Context, hit tguser.SearchHit) error {
	if s.TG == nil {
		return ErrNoAccount
	}
	err := s.TG.Copy(ctx, tguser.SourceRef{ChannelID: hit.ChannelID, AccessHash: hit.AccessHash}, s.withSubtitle(ctx, hit))
	if err != nil {
		return err
	}
	s.scanLibrary()
	return nil
}

// denied reports a hit of a channel or a signer that failed too often.
func (s *Service) denied(ctx context.Context, hit tguser.SearchHit) bool {
	if s.deniedID(ctx, catalog.TrustChannel, channelKey(hit.ChannelID)) {
		return true
	}
	id := signerOf(hit)
	return id != "" && s.deniedID(ctx, catalog.TrustKey, id)
}

// deniedID reads the store and not the cache of the search loop, which another goroutine writes.
func (s *Service) deniedID(ctx context.Context, kind, id string) bool {
	if s.Store == nil {
		return false
	}
	trust, err := s.Store.GetTrust(ctx, kind, id)
	s.warn("read trust", err)
	return trust.Denied
}

// picks collects files without the ones that cannot be copied and the same file seen twice.
type picks struct {
	library int64
	seen    map[string]bool
	hits    []tguser.SearchHit
}

func (p *picks) add(hit tguser.SearchHit) {
	if hit.NoForward || hit.MessageID == 0 || hit.ChannelID == 0 || hit.ChannelID == p.library {
		return
	}
	// A forwarded file keeps its name and size in every channel.
	key := hit.Name + "/" + strconv.FormatInt(hit.Size, 10)
	if hit.Name == "" {
		key = hitKey(hit)
	}
	if !p.seen[key] {
		p.seen[key] = true
		p.hits = append(p.hits, hit)
	}
}
