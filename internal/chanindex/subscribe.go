package chanindex

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// NoticePrefix is how a message that announces new channels starts. The index sends it on its own
// to whoever subscribed to a tag of the channels.
const NoticePrefix = "new channels:"

// Announced is a channel the index announced.
type Announced struct {
	// Ref is @name, c/<id> or +invite, as on a result page.
	Ref string
	// Tags are those of the channel that were subscribed to.
	Tags []string
}

// Subscribe asks to be told about channels that get a tag from now on.
func (c *Client) Subscribe(ctx context.Context, tag string) error {
	return c.tell(ctx, "/subscribe "+tag, "ok "+tag)
}

// Unsubscribe stops that. A tag that was not subscribed to is fine too.
func (c *Client) Unsubscribe(ctx context.Context, tag string) error {
	return c.tell(ctx, "/unsubscribe "+tag, "ok", "no")
}

// tell sends a command and reports an answer that is none of the expected ones.
func (c *Client) tell(ctx context.Context, command string, expected ...string) error {
	reply, err := c.TG.TalkToBot(ctx, c.Bot, command, c.wait())
	if err != nil {
		return err
	}
	reply = strings.TrimSpace(reply)
	for _, want := range expected {
		if reply == want {
			return nil
		}
	}
	if reply == "limited" {
		return ErrLimited
	}
	return fmt.Errorf("the index answered: %s", firstLine(reply))
}

// ParseNotice reads the channels of an announcement, one a line: link, tags, members and title.
// A line that does not read so is left out.
func ParseNotice(text string) []Announced {
	var out []Announced
	for _, line := range strings.Split(strings.TrimPrefix(text, NoticePrefix), "\n") {
		if item, ok := parseAnnounced(strings.Fields(line)); ok {
			out = append(out, item)
		}
	}
	return out
}

func parseAnnounced(fields []string) (Announced, bool) {
	if len(fields) < 3 {
		return Announced{}, false
	}
	ref, ok := refOf(fields[0])
	if !ok {
		return Announced{}, false
	}
	for i, field := range fields[1:] {
		if _, err := strconv.Atoi(field); err == nil {
			return Announced{Ref: ref, Tags: fields[1 : i+1]}, i > 0
		}
	}
	return Announced{}, false
}

func refOf(link string) (string, bool) {
	if strings.HasPrefix(link, "c/") || strings.HasPrefix(link, "+") {
		return link, true
	}
	name, ok := strings.CutPrefix(link, "https://t.me/")
	if !ok || name == "" {
		return "", false
	}
	if strings.HasPrefix(name, "+") {
		return name, true
	}
	return "@" + name, true
}
