package tgsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// schedRec is one title's search history. Times are unix seconds.
type schedRec struct {
	First    int64 `json:"first"`
	Last     int64 `json:"last"`
	Tries    int   `json:"tries"`
	Digital  bool  `json:"digital"`
	Released int64 `json:"released,omitempty"`
}

func schedKey(q Query) string { return "tgsearch.sched." + q.Text() }

// nextTry is when a title that found nothing should be searched again.
// Day 0 is every 6 hours, days 1 to 4 once a day, days 4 to 12 every 2 days,
// and after that every 6 days. A digital release that is less than 3 days old
// stays on the 6 hour cadence. A record with no last try is due now.
func nextTry(rec schedRec, now time.Time, digitalOut bool) time.Time {
	now = now.UTC()
	if rec.Last == 0 {
		return now
	}
	last := time.Unix(rec.Last, 0).UTC()
	first := last
	if rec.First != 0 {
		first = time.Unix(rec.First, 0).UTC()
	}
	age := last.Sub(first)
	if age < 0 {
		age = 0
	}
	wait := cadence(age)
	if digitalOut && rec.Released > 0 {
		rel := time.Unix(rec.Released, 0).UTC()
		if !now.Before(rel) && now.Sub(rel) < 72*time.Hour {
			wait = 6 * time.Hour
		}
	}
	return last.Add(wait)
}

func cadence(age time.Duration) time.Duration {
	switch {
	case age < 24*time.Hour:
		return 6 * time.Hour
	case age < 4*24*time.Hour:
		return 24 * time.Hour
	case age < 12*24*time.Hour:
		return 48 * time.Hour
	default:
		return 6 * 24 * time.Hour
	}
}

func (s *Service) coolingDown(ctx context.Context, q Query) bool {
	if s.Limits.withDefaults().QueryCooldown < 0 || q.Text() == "" {
		return false
	}
	rec := s.loadSched(ctx, q)
	if rec.Last == 0 {
		return false
	}
	return s.now().UTC().Before(nextTry(rec, s.now(), q.DigitalOut))
}

// noteSearched records a finished search. A series that just got episodes likely has more, so it
// stays due for the next pass and its cadence starts again.
func (s *Service) noteSearched(ctx context.Context, q Query, o Outcome) {
	if s.Limits.withDefaults().QueryCooldown < 0 || q.Text() == "" {
		return
	}
	rec := s.loadSched(ctx, q)
	now := s.now().UTC().Unix()
	if rec.First == 0 {
		rec.First = now
	}
	rec.Last = now
	rec.Tries++
	if o == Copied && !q.Movie {
		rec.First, rec.Last = now, 0
	}
	rec.Digital = q.DigitalOut
	rec.Released = releasedOf(rec, q)
	s.writeSched(ctx, q, rec)
}

// releasedOf is the release to store. That of a series is its newest episode, and only moves on:
// other lists know the same series by the day it started.
func releasedOf(rec schedRec, q Query) int64 {
	if q.Release.IsZero() {
		return rec.Released
	}
	released := q.Release.UTC().Unix()
	if !q.Movie {
		released = max(released, rec.Released)
	}
	return released
}

// makeDue drops the wait of a title. Unlike forgetSearch it keeps what was copied, so a file that
// somebody removed does not come back.
func (s *Service) makeDue(ctx context.Context, q Query) {
	if rec := s.readSched(ctx, q); rec.Last != 0 {
		rec.Last = 0
		s.writeSched(ctx, q, rec)
	}
}

// forgetSearch makes a title due now. The next search counts as its first. A file that was copied
// before may be gone from the channel, so the channel is asked again. An episode that is still on its
// way there is not copied twice.
func (s *Service) forgetSearch(ctx context.Context, q Query) {
	if q.Text() == "" {
		return
	}
	if rec := s.loadSched(ctx, q); rec.Last != 0 {
		s.writeSched(ctx, q, schedRec{Digital: rec.Digital, Released: rec.Released})
	}
	s.forgetTag(ctx, "refused:"+q.Text(), s.now())
	if q.Movie {
		s.forgetTag(ctx, q.Text(), s.now())
		return
	}
	for _, e := range q.Back {
		s.forgetTag(ctx, fmt.Sprintf("%s_%d_%d", q.Text(), e.Season, e.Number), s.now())
	}
	arrived := s.now().Add(-intakeTime)
	if len(q.Asked) == 0 {
		s.forgetTag(ctx, q.Text(), arrived)
		return
	}
	for _, season := range q.Asked {
		s.forgetTag(ctx, fmt.Sprintf("%s_%d", q.Text(), season), arrived)
	}
}

func (s *Service) dueAt(ctx context.Context, q Query) time.Time {
	if s.Limits.withDefaults().QueryCooldown < 0 {
		return time.Time{}
	}
	rec := s.readSched(ctx, q)
	if rec.Last == 0 {
		return s.now().UTC()
	}
	return nextTry(rec, s.now(), q.DigitalOut)
}

func (s *Service) loadSched(ctx context.Context, q Query) schedRec {
	rec := s.readSched(ctx, q)
	changed := false
	if rec.First == 0 && rec.Last == 0 {
		if old := s.oldStamp(ctx, q); old > 0 {
			rec.First, rec.Last, rec.Tries = old, old, 1
			changed = true
		}
	}
	// An episode that came out since starts the short cadence again.
	if !q.Movie && rec.First != 0 && !q.Release.IsZero() && q.Release.UTC().Unix() > rec.Released {
		rec.First, rec.Last, rec.Tries = s.now().UTC().Unix(), 0, 0
	}
	if released := releasedOf(rec, q); released != rec.Released {
		rec.Released = released
		changed = true
	}
	// A new digital release starts the short cadence again.
	if q.DigitalOut && !rec.Digital {
		if rec.First != 0 {
			rec.First = s.now().UTC().Unix()
			rec.Last = 0
			rec.Tries = 0
		}
		rec.Digital = true
		changed = true
	}
	if changed {
		s.writeSched(ctx, q, rec)
	}
	return rec
}

func (s *Service) readSched(ctx context.Context, q Query) schedRec {
	key := schedKey(q)
	raw := ""
	if s.Store != nil {
		got, err := s.Store.StateValue(ctx, key)
		if err != nil {
			s.warn("read search schedule", err)
		} else {
			raw = got
		}
	} else if s.sched != nil {
		raw = s.sched[key]
	}
	var rec schedRec
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &rec)
	}
	return rec
}

func (s *Service) writeSched(ctx context.Context, q Query, rec schedRec) {
	raw, err := json.Marshal(rec)
	if err != nil {
		return
	}
	key := schedKey(q)
	if s.sched == nil {
		s.sched = map[string]string{}
	}
	s.sched[key] = string(raw)
	if s.Store != nil {
		s.warn("store search schedule", s.Store.SetStateValue(ctx, key, string(raw)))
	}
}

func (s *Service) oldStamp(ctx context.Context, q Query) int64 {
	key := "tgsearch.q." + q.Text()
	raw := ""
	if s.Store != nil {
		got, err := s.Store.StateValue(ctx, key)
		if err != nil {
			return 0
		}
		raw = got
	} else if s.sched != nil {
		raw = s.sched[key]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
