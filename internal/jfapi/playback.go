package jfapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/events"
	"github.com/Aryan-mor/kino/internal/extsubs"
)

const (
	maxBody = 1 << 20
	// A position in the first part of a video is not worth resuming, and one in the last part
	// means it was watched to the end. These are the limits of Jellyfin.
	minResumePercent = 5
	maxResumePercent = 90
)

// readBody decodes an optional JSON body. Names in it match in any case.
func readBody(r *http.Request, into any) error {
	err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(into)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (s *Server) handlePlaybackInfo(w http.ResponseWriter, r *http.Request) {
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	var body struct {
		MediaSourceID string `json:"MediaSourceId"`
	}
	if err := readBody(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if n.folder() || n.Kind == kindPhoto {
		http.Error(w, "this item cannot be played", http.StatusNotFound)
		return
	}
	wanted := *n
	if id := normalID(firstOf(queryOf(r).get("mediasourceid"), body.MediaSourceID)); id != "" {
		v, ok := n.version(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		wanted.Files = []version{v}
	}
	sources, err := s.sources(r.Context(), &wanted, true, sessionOf(r).Token)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"MediaSources": sources, "PlaySessionId": randomHex(16)})
}

// handleStream sends the file itself, whatever else the player asks for. There is no transcoder.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if name := r.PathValue("stream"); name != "" && name != "stream" && !strings.HasPrefix(name, "stream.") {
		http.NotFound(w, r)
		return
	}
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	v, ok := n.version(firstOf(normalID(queryOf(r).get("mediasourceid")), normalID(r.PathValue("itemid"))))
	if !ok {
		http.NotFound(w, r)
		return
	}
	file := v.File
	file.MIME = contentType(file)
	s.opts.Streams.ServeFile(w, r, file)
}

func (s *Server) handleSubtitle(w http.ResponseWriter, r *http.Request) {
	stem, ext, _ := strings.Cut(r.PathValue("name"), ".")
	index, err := strconv.Atoi(r.PathValue("index"))
	if stem != "stream" || err != nil {
		http.NotFound(w, r)
		return
	}
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	v, ok := n.version(normalID(r.PathValue("sourceid")))
	if !ok {
		http.NotFound(w, r)
		return
	}
	src, err := s.source(r.Context(), n, v, true, "")
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, m := range src.MediaStreams {
		if m.Index == index && m.track != nil {
			s.writeSubtitle(w, r, *m.track, ext)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) writeSubtitle(w http.ResponseWriter, r *http.Request, track extsubs.Track, ext string) {
	format := track.Format
	if ext != "" {
		format = extsubs.Format(ext)
	}
	ticks, _ := strconv.ParseInt(firstOf(r.PathValue("start"), queryOf(r).get("startpositionticks")), 10, 64)
	text, err := s.subs.Read(track)
	if err != nil {
		s.fail(w, err)
		return
	}
	out, err := extsubs.Convert(text, track.Format, format, time.Duration(ticks)*100)
	if errors.Is(err, extsubs.ErrFormat) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", extsubs.ContentType(format))
	_, _ = io.WriteString(w, out)
}

// playReport is what a player says about its progress. Position is nil when it did not say.
type playReport struct {
	ItemID   string `json:"ItemId"`
	SourceID string `json:"MediaSourceId"`
	Position *int64 `json:"PositionTicks"`
	Failed   bool   `json:"Failed"`
}

// handleReport records what a player says. started is true for the first report of a playback.
func (s *Server) handleReport(started bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var report playReport
		if err := readBody(r, &report); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		snap, ok := s.snapshot(w, r)
		if !ok {
			return
		}
		n := snap.byID[normalID(report.ItemID)]
		if n == nil || n.folder() {
			http.NotFound(w, r)
			return
		}
		if !report.Failed {
			total, finished := s.runtimeTicks(n), false
			err := s.store.UpdatePlayState(r.Context(), sessionOf(r).User.ID, []string{n.ID}, func(p *PlayState) {
				p.LastPlayed = time.Now()
				if started {
					p.PlayCount++
				}
				if report.Position != nil {
					before := p.Played
					p.moveTo(*report.Position, total)
					finished = p.Played && !before
				}
			})
			if err != nil {
				s.fail(w, err)
				return
			}
			if finished {
				played, _ := n.version(normalID(report.SourceID))
				s.opts.Events.Publish(events.Event{Name: events.PlaybackFinished, File: played.File, UserID: sessionOf(r).User.ID})
			}
			if report.Position != nil {
				s.warmNext(r.Context(), sessionOf(r).User.ID, n, normalID(report.SourceID), *report.Position, total)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// moveTo stores where playback is. Reaching the end marks the item as played. Without a known
// running time every position is kept.
func (p *PlayState) moveTo(position, total int64) {
	position = max(position, 0)
	if total <= 0 {
		p.PositionTicks = position
		return
	}
	switch percent := position * 100 / total; {
	case percent < minResumePercent:
		p.PositionTicks = 0
	case percent >= maxResumePercent:
		p.PositionTicks, p.Played = 0, true
	default:
		p.PositionTicks = position
	}
}

// mark changes the state of an item for the viewer and answers with the new state.
func (s *Server) mark(w http.ResponseWriter, r *http.Request, nodes func(*node) []*node, change func(*PlayState)) {
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	var ids []string
	for _, target := range nodes(n) {
		ids = append(ids, target.ID)
	}
	user := viewer(r)
	// Settled first, or a waiting mark would come back after this change took it away.
	if err := s.settleFavorites(r.Context(), user); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.UpdatePlayState(r.Context(), user, ids, change); err != nil {
		s.fail(w, err)
		return
	}
	plays, err := s.playStates(r.Context(), user)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, s.userDataOf(n, plays))
}

func itself(n *node) []*node { return []*node{n} }

// handlePlayed marks an item as watched or not. A series or season stands for all its episodes.
func (s *Server) handlePlayed(played bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		at := time.Now()
		if t, err := time.Parse(time.RFC3339, queryOf(r).get("dateplayed")); err == nil {
			at = t
		}
		s.mark(w, r, (*node).leaves, func(p *PlayState) {
			p.Played, p.PositionTicks = played, 0
			if played {
				p.PlayCount, p.LastPlayed = max(p.PlayCount, 1), at
			} else {
				p.PlayCount, p.LastPlayed = 0, time.Time{}
			}
		})
	}
}

func (s *Server) handleFavorite(favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mark(w, r, itself, func(p *PlayState) { p.Favorite = favorite })
	}
}

func (s *Server) handleUserData(w http.ResponseWriter, r *http.Request) {
	n, ok := s.node(w, r)
	if !ok {
		return
	}
	plays, err := s.playStates(r.Context(), viewer(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, s.userDataOf(n, plays))
}
