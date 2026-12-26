package jfapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/Aryan-mor/kino/internal/syncplay"
)

const (
	// syncPlayGrace is how long a device may be without a connection before it leaves its group. The
	// others wait for it meanwhile.
	syncPlayGrace   = 15 * time.Second
	maxGroupName    = 200
	maxGroupItems   = 5000
	createsAndJoins = "CreateAndJoinGroups"
)

func (s *Server) startSyncPlay(grace time.Duration) {
	s.sockets = &sockets{open: map[string][]*socket{}, grace: grace, gone: func(token string) { s.together.Drop(token) }}
	s.together = syncplay.New(time.Now, func(token, kind string, data any) {
		s.sockets.send(token, socketMessage{Type: kind, Data: data})
	})
}

func (s *Server) handleGroups(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.together.List())
}

func (s *Server) handleGroup(w http.ResponseWriter, r *http.Request) {
	info, ok := s.together.Group(normalID(r.PathValue("groupid")))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, info)
}

func (s *Server) handleNewGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupName string `json:"GroupName"`
	}
	if err := readBody(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.GroupName)
	if len([]rune(name)) > maxGroupName {
		http.Error(w, "the name of the group is too long", http.StatusBadRequest)
		return
	}
	me := sessionOf(r)
	info := s.together.Create(me.Token, me.User.Name, name)
	s.sockets.watch(me.Token)
	writeJSON(w, info)
}

func (s *Server) handleJoinGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID string `json:"GroupId"`
	}
	if err := readBody(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	me := sessionOf(r)
	s.together.Join(me.Token, me.User.Name, normalID(body.GroupID))
	s.sockets.watch(me.Token)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLeaveGroup(w http.ResponseWriter, r *http.Request) {
	s.together.Leave(sessionOf(r).Token)
	w.WriteHeader(http.StatusNoContent)
}

// handleTime lets an app work out how far its clock is from the one here.
func handleTime(w http.ResponseWriter, _ *http.Request) {
	received := syncplay.Stamp(time.Now())
	writeJSON(w, map[string]string{"RequestReceptionTime": received, "ResponseTransmissionTime": syncplay.Stamp(time.Now())})
}

// ask answers a request without a body.
func (s *Server) ask(request syncplay.Request) http.HandlerFunc {
	return askWith(s, func(struct{}) (syncplay.Request, string) { return request, "" })
}

// askWith answers a request with a body. read turns the body into what the group is asked, or says
// what is wrong with it.
func askWith[T any](s *Server, read func(T) (request syncplay.Request, wrong string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body T
		if err := readBody(r, &body); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		request, wrong := read(body)
		if wrong != "" {
			http.Error(w, wrong, http.StatusBadRequest)
			return
		}
		s.together.Do(sessionOf(r).Token, request)
		w.WriteHeader(http.StatusNoContent)
	}
}

type entryBody struct {
	EntryID string `json:"PlaylistItemId"`
}

type reportBody struct {
	When      time.Time `json:"When"`
	Position  int64     `json:"PositionTicks"`
	IsPlaying bool      `json:"IsPlaying"`
	EntryID   string    `json:"PlaylistItemId"`
}

type modeBody struct {
	Mode string `json:"Mode"`
}

func askEntry(s *Server, request func(id string) syncplay.Request) http.HandlerFunc {
	return askWith(s, func(b entryBody) (syncplay.Request, string) { return request(normalID(b.EntryID)), "" })
}

func askReport(s *Server, request func(syncplay.Report) syncplay.Request) http.HandlerFunc {
	return askWith(s, func(b reportBody) (syncplay.Request, string) {
		return request(syncplay.Report{When: b.When, Position: b.Position, IsPlaying: b.IsPlaying, EntryID: normalID(b.EntryID)}), ""
	})
}

func (s *Server) syncPlayRoutes(user func(h http.HandlerFunc, patterns ...string)) {
	user(s.handleGroups, "GET /syncplay/list")
	user(s.handleGroup, "GET /syncplay/{groupid}")
	user(s.handleNewGroup, "POST /syncplay/new")
	user(s.handleJoinGroup, "POST /syncplay/join")
	user(s.handleLeaveGroup, "POST /syncplay/leave")

	user(s.handleGroupQueue, "POST /syncplay/setnewqueue")
	user(s.handleAddToQueue, "POST /syncplay/queue")
	user(askWith(s, func(b struct {
		IDs     []string `json:"PlaylistItemIds"`
		Clear   bool     `json:"ClearPlaylist"`
		Playing bool     `json:"ClearPlayingItem"`
	}) (syncplay.Request, string) {
		if b.Clear {
			return syncplay.Clear(b.Playing), ""
		}
		return syncplay.Remove(normalIDs(b.IDs)), ""
	}), "POST /syncplay/removefromplaylist")
	user(askWith(s, func(b struct {
		entryBody
		NewIndex int `json:"NewIndex"`
	}) (syncplay.Request, string) {
		return syncplay.Move(normalID(b.EntryID), b.NewIndex), ""
	}), "POST /syncplay/moveplaylistitem")
	user(askEntry(s, syncplay.Select), "POST /syncplay/setplaylistitem")
	user(askEntry(s, syncplay.Next), "POST /syncplay/nextitem")
	user(askEntry(s, syncplay.Previous), "POST /syncplay/previousitem")
	user(askWith(s, func(b modeBody) (syncplay.Request, string) {
		if !syncplay.ValidRepeat(b.Mode) {
			return nil, "unknown repeat mode"
		}
		return syncplay.SetRepeat(b.Mode), ""
	}), "POST /syncplay/setrepeatmode")
	user(askWith(s, func(b modeBody) (syncplay.Request, string) {
		if b.Mode != syncplay.Shuffle && b.Mode != syncplay.Sorted {
			return nil, "unknown shuffle mode"
		}
		return syncplay.SetShuffle(b.Mode == syncplay.Shuffle), ""
	}), "POST /syncplay/setshufflemode")

	user(s.ask(syncplay.Unpause), "POST /syncplay/unpause")
	user(s.ask(syncplay.Pause), "POST /syncplay/pause")
	user(s.ask(syncplay.Stop), "POST /syncplay/stop")
	user(askWith(s, func(b struct {
		Position int64 `json:"PositionTicks"`
	}) (syncplay.Request, string) {
		return syncplay.Seek(b.Position), ""
	}), "POST /syncplay/seek")
	user(askReport(s, syncplay.Buffering), "POST /syncplay/buffering")
	user(askReport(s, syncplay.Ready), "POST /syncplay/ready")
	user(askWith(s, func(b struct {
		Ping float64 `json:"Ping"`
	}) (syncplay.Request, string) {
		return syncplay.Ping(time.Duration(min(max(b.Ping, 0), 1e6) * float64(time.Millisecond))), ""
	}), "POST /syncplay/ping")
	user(askWith(s, func(b struct {
		IgnoreWait bool `json:"IgnoreWait"`
	}) (syncplay.Request, string) {
		return syncplay.IgnoreWait(b.IgnoreWait), ""
	}), "POST /syncplay/setignorewait")
}

func (s *Server) handleGroupQueue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Queue    []string `json:"PlayingQueue"`
		At       int      `json:"PlayingItemPosition"`
		Position int64    `json:"StartPositionTicks"`
	}
	s.withItems(w, r, &body, func() []string { return body.Queue }, func(items []syncplay.Item) syncplay.Request {
		return syncplay.SetQueue(items, body.At, body.Position)
	})
}

func (s *Server) handleAddToQueue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []string `json:"ItemIds"`
		Mode  string   `json:"Mode"`
	}
	s.withItems(w, r, &body, func() []string { return body.Items }, func(items []syncplay.Item) syncplay.Request {
		return syncplay.Add(items, body.Mode == "QueueNext")
	})
}

// withItems reads a body that names videos, and asks the group once all of them were found.
func (s *Server) withItems(w http.ResponseWriter, r *http.Request, body any, ids func() []string, request func([]syncplay.Item) syncplay.Request) {
	if err := readBody(r, body); err != nil || len(ids()) == 0 || len(ids()) > maxGroupItems {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	snap, ok := s.snapshot(w, r)
	if !ok {
		return
	}
	var items []syncplay.Item
	for _, id := range normalIDs(ids()) {
		n := snap.byID[id]
		if n == nil || n.folder() || n.Kind == kindPhoto {
			http.Error(w, "a video of the queue is not in the library", http.StatusNotFound)
			return
		}
		items = append(items, syncplay.Item{ID: id, Ticks: int64(fileSeconds(n.Files[0].File)) * ticksPerSecond})
	}
	s.together.Do(sessionOf(r).Token, request(items))
	w.WriteHeader(http.StatusNoContent)
}

func normalIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = normalID(id)
	}
	return out
}
