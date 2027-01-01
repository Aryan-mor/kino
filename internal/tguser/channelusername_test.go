package tguser

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestChannelUsernameComesWithTheMessages(t *testing.T) {
	res := &tg.MessagesChannelMessages{Chats: []tg.ChatClass{
		&tg.Channel{ID: 1, Username: "other"}, &tg.Channel{ID: 2, Username: "subs"},
	}}
	if got := channelUsername(res, 2); got != "subs" {
		t.Errorf("username = %q", got)
	}
	if got := channelUsername(res, 3); got != "" {
		t.Errorf("username of a channel that did not come = %q", got)
	}
}
