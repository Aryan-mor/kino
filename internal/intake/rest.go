package intake

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/Aryan-mor/kino/internal/media"
)

// postponed marks a file that cannot be handled now: Telegram did not give its bytes, or TMDB did
// not answer about it. Like a transient error it never rejects the file, but the file rests longer
// after each try, so it does not take up every pass.
type postponed struct{ err error }

func (p postponed) Error() string { return p.err.Error() }
func (p postponed) Unwrap() error { return p.err }

// readFailure sorts a failed read: only bytes Telegram would not give make the file rest.
func readFailure(err error) error {
	if errors.Is(err, media.ErrDownload) {
		return postponed{err}
	}
	return transient{err}
}

// readWaits are the rests after the first failed reads of one file. After the last one the rest
// doubles each time, up to 32 days.
var readWaits = []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

func readWait(tries int) time.Duration {
	if tries <= len(readWaits) {
		return readWaits[tries-1]
	}
	return readWaits[len(readWaits)-1] << min(tries-len(readWaits), 5)
}

// restRec is stored, so that a restart does not start the short rests again.
type restRec struct {
	Tries int   `json:"tries"`
	Until int64 `json:"until"`
}

func restKey(id int) string { return "inbox.rest." + strconv.Itoa(id) }

func (s *Service) restOf(ctx context.Context, id int) restRec {
	var rec restRec
	raw, err := s.Cat.StateValue(ctx, restKey(id))
	if err != nil {
		s.log().Warn("cannot read the rest of a file", "message", id, "err", err)
		return rec
	}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &rec)
	}
	return rec
}

func (s *Service) resting(ctx context.Context, id int) bool {
	return s.now().Unix() < s.restOf(ctx, id).Until
}

func (s *Service) rest(ctx context.Context, id int, why error) {
	rec := s.restOf(ctx, id)
	rec.Tries++
	wait := readWait(rec.Tries)
	rec.Until = s.now().Add(wait).Unix()
	s.log().Warn("cannot handle an inbox file, trying again later", "message", id, "wait", wait, "err", why)
	raw, err := json.Marshal(rec)
	if err == nil {
		err = s.Cat.SetStateValue(ctx, restKey(id), string(raw))
	}
	if err != nil {
		s.log().Warn("cannot store the rest of a file", "message", id, "err", err)
	}
}
