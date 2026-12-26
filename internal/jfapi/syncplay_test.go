package jfapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// guest is one app: a signed-in device with a socket.
type guest struct {
	*rig
	token string
	conn  *websocket.Conn
}

func (r *rig) guest(name string) *guest {
	r.Helper()
	r.signInAs(name)
	v := &guest{rig: r, token: r.token}
	conn, _, err := websocket.Dial(r.Context(), "ws"+strings.TrimPrefix(r.http.URL, "http")+"/socket?api_key="+v.token, nil)
	if err != nil {
		r.Fatal(err)
	}
	v.conn = conn
	r.Cleanup(func() { _ = conn.CloseNow() })
	return v
}

func (v *guest) ask(status int, method, path, body string) reply {
	v.Helper()
	v.rig.token = v.token
	return v.do(status, method, "/SyncPlay/"+path, body)
}

type groupMessage struct {
	MessageType string
	Data        struct {
		GroupID       string `json:"GroupId"`
		Type, Command string
		When          time.Time
		EntryID       string `json:"PlaylistItemId"`
		PositionTicks int64
		Data          json.RawMessage
	}
}

// wait reads messages until one about the group has the type or the command.
func (v *guest) wait(want string) groupMessage {
	v.Helper()
	ctx, cancel := context.WithTimeout(v.Context(), 5*time.Second)
	defer cancel()
	for {
		_, raw, err := v.conn.Read(ctx)
		if err != nil {
			v.Fatalf("no %s: %v", want, err)
		}
		var m groupMessage
		if !strings.Contains(string(raw), `"SyncPlay`) {
			continue
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			v.Fatal(err)
		}
		if m.Data.Type == want || m.Data.Command == want {
			return m
		}
	}
}

func (v *guest) ready(entry string, ticks int64) {
	v.Helper()
	v.ask(http.StatusNoContent, "POST", "Ready", fmt.Sprintf(`{"When":%q,"PositionTicks":%d,"IsPlaying":false,"PlaylistItemId":%q}`,
		time.Now().UTC().Format(time.RFC3339Nano), ticks, entry))
}

func TestWatchingTogether(t *testing.T) {
	r := newRig(t)
	ann, bob := r.guest("ann"), r.guest("bob")

	var group struct {
		GroupID      string `json:"GroupId"`
		GroupName    string
		State        string
		Participants []string
	}
	created := ann.ask(http.StatusOK, "POST", "New", `{"GroupName":" evening "}`)
	if err := json.Unmarshal(created.body, &group); err != nil || group.GroupName != "evening" || group.State != "Idle" {
		t.Fatalf("created %s (%v)", created.body, err)
	}
	ann.wait("GroupJoined")
	bob.ask(http.StatusNoContent, "POST", "Join", fmt.Sprintf(`{"GroupId":%q}`, group.GroupID))
	bob.wait("GroupJoined")
	if got := string(ann.wait("UserJoined").Data.Data); got != `"bob"` {
		t.Errorf("ann heard that %s joined", got)
	}
	if list := string(bob.ask(http.StatusOK, "GET", "List", "").body); !strings.Contains(list, `"Participants":["ann","bob"]`) {
		t.Errorf("groups %s", list)
	}
	bob.ask(http.StatusOK, "GET", group.GroupID, "")

	ann.ask(http.StatusNoContent, "POST", "SetNewQueue",
		fmt.Sprintf(`{"PlayingQueue":[%q,%q],"PlayingItemPosition":1,"StartPositionTicks":50}`, r.id(arrival), r.id(matrixHD)))
	var queue struct {
		Playlist []struct {
			ItemID  string `json:"ItemId"`
			EntryID string `json:"PlaylistItemId"`
		}
		PlayingItemIndex int
	}
	if err := json.Unmarshal(bob.wait("PlayQueue").Data.Data, &queue); err != nil || queue.PlayingItemIndex != 1 || queue.Playlist[1].ItemID != r.id(matrixHD) {
		t.Fatalf("queue %+v (%v)", queue, err)
	}
	entry := queue.Playlist[1].EntryID
	ann.ready(entry, 50)
	bob.ready(entry, 50)
	forAnn, forBob := ann.wait("Unpause"), bob.wait("Unpause")
	if !forAnn.Data.When.Equal(forBob.Data.When) || !forAnn.Data.When.After(time.Now()) || forBob.Data.PositionTicks != 50 || forBob.Data.EntryID != entry {
		t.Errorf("ann plays %+v and bob %+v", forAnn.Data, forBob.Data)
	}

	r.server.sockets.grace = 10 * time.Millisecond
	_ = bob.conn.CloseNow() // the app is gone without a word
	if got := string(ann.wait("UserLeft").Data.Data); got != `"bob"` {
		t.Errorf("%s left", got)
	}
	ann.ask(http.StatusNoContent, "POST", "Leave", "")
	ann.wait("GroupLeft")
	if list := string(ann.ask(http.StatusOK, "GET", "List", "").body); strings.TrimSpace(list) != "[]" {
		t.Errorf("groups that are left: %s", list)
	}
}

func TestAnAppThatComesBackInTimeStaysInItsGroup(t *testing.T) {
	r := newRig(t)
	ann, bob := r.guest("ann"), r.guest("bob")
	ann.ask(http.StatusOK, "POST", "New", `{"GroupName":"evening"}`)
	joined := ann.wait("GroupJoined")
	bob.ask(http.StatusNoContent, "POST", "Join", fmt.Sprintf(`{"GroupId":%q}`, joined.Data.GroupID))
	r.server.sockets.grace = 300 * time.Millisecond
	_ = bob.conn.CloseNow()
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(r.http.URL, "http")+"/socket?api_key="+bob.token, nil)
	if err != nil {
		t.Fatal(err)
	}
	bob.conn = conn
	defer func() { _ = conn.CloseNow() }()
	time.Sleep(500 * time.Millisecond)
	if list := string(ann.ask(http.StatusOK, "GET", "List", "").body); !strings.Contains(list, `"bob"`) {
		t.Errorf("groups %s", list)
	}
}

func TestSyncPlayRefusesWhatItCannotUse(t *testing.T) {
	r := newRig(t)
	ann := r.guest("ann")
	ann.ask(http.StatusBadRequest, "POST", "New", fmt.Sprintf(`{"GroupName":%q}`, strings.Repeat("a", maxGroupName+1)))
	ann.ask(http.StatusNotFound, "GET", "00000000000000000000000000000001", "")
	ann.ask(http.StatusNoContent, "POST", "Pause", "")
	ann.wait("NotInGroup")
	ann.ask(http.StatusOK, "POST", "New", `{"GroupName":"evening"}`)
	ann.ask(http.StatusNotFound, "POST", "Queue", `{"ItemIds":["00000000000000000000000000000001"],"Mode":"Queue"}`)
	ann.ask(http.StatusNotFound, "POST", "Queue", fmt.Sprintf(`{"ItemIds":[%q],"Mode":"Queue"}`, r.id(homePhoto)))
	ann.ask(http.StatusBadRequest, "POST", "Queue", `{"ItemIds":[]}`)
	ann.ask(http.StatusBadRequest, "POST", "SetRepeatMode", `{"Mode":"Sometimes"}`)
	ann.ask(http.StatusBadRequest, "POST", "Seek", `nonsense`)

	ann.rig.token = "nobody"
	ann.do(http.StatusUnauthorized, "GET", "/SyncPlay/List", "")
	var clock map[string]time.Time
	r.get("/GetUtcTime", &clock)
	if d := time.Since(clock["ResponseTransmissionTime"]); d.Abs() > time.Minute || clock["RequestReceptionTime"].IsZero() {
		t.Errorf("the time here is %v", clock)
	}
}

// An app that reads nothing must not hold up the others.
func TestASlowSocketIsCutOff(t *testing.T) {
	ended := false
	s := &sockets{open: map[string][]*socket{}}
	slow, fine := &socket{out: make(chan socketMessage, 1), end: func() { ended = true }}, &socket{out: make(chan socketMessage, 2)}
	s.add("a", slow)
	s.add("a", fine)
	s.send("a", socketMessage{Type: "one"})
	s.send("a", socketMessage{Type: "two"})
	if !ended || len(fine.out) != 2 {
		t.Errorf("slow one ended: %v, the other got %d messages", ended, len(fine.out))
	}
}
