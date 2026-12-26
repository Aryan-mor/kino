package syncplay

import "time"

// Kinds of message, as Jellyfin names them on the socket.
const (
	KindUpdate  = "SyncPlayGroupUpdate"
	KindCommand = "SyncPlayCommand"
)

// noGroup is the id in an update that is about no group.
const noGroup = "00000000000000000000000000000000"

// State is what a group does.
type State string

const (
	idle    State = "Idle"
	waiting State = "Waiting"
	paused  State = "Paused"
	playing State = "Playing"
)

// Info describes a group to an app.
type Info struct {
	ID           string   `json:"GroupId"`
	Name         string   `json:"GroupName"`
	State        State    `json:"State"`
	Participants []string `json:"Participants"`
	UpdatedAt    string   `json:"LastUpdatedAt"`
}

type update struct {
	GroupID string `json:"GroupId"`
	Type    string `json:"Type"`
	Data    any    `json:"Data"`
}

type stateUpdate struct {
	State  State  `json:"State"`
	Reason string `json:"Reason"`
}

type queueUpdate struct {
	Reason        string  `json:"Reason"`
	LastUpdate    string  `json:"LastUpdate"`
	Playlist      []entry `json:"Playlist"`
	PlayingIndex  int     `json:"PlayingItemIndex"`
	StartPosition int64   `json:"StartPositionTicks"`
	IsPlaying     bool    `json:"IsPlaying"`
	ShuffleMode   string  `json:"ShuffleMode"`
	RepeatMode    string  `json:"RepeatMode"`
}

type command struct {
	GroupID  string `json:"GroupId"`
	EntryID  string `json:"PlaylistItemId"`
	When     string `json:"When"`
	Command  string `json:"Command"`
	Position int64  `json:"PositionTicks"`
	Emitted  string `json:"EmittedAt"`
}

// Stamp writes a time as Jellyfin does.
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.0000000Z") }
