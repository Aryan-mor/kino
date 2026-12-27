package hashindex

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// NoticePrefix is how a message that announces new links starts. The index sends it on its own to
// whoever subscribed to a hashtag of the links.
const NoticePrefix = "new links:"

// Title is a film or series whose new files are announced.
type Title struct {
	TMDB  int
	Movie bool
}

// pattern is what to subscribe to. A film's also covers longer ids that start with its own, so the
// id in an announced tag is compared again.
func (t Title) pattern() string {
	if t.Movie {
		return fmt.Sprintf("#tm_m_%d", t.TMDB)
	}
	return fmt.Sprintf("#tm_tv_%d_*", t.TMDB)
}

var reTitle = regexp.MustCompile(`^#tm_(m|tv)_(\d+)(?:_|$)`)

func titleOf(tag string) (Title, bool) {
	m := reTitle.FindStringSubmatch(tag)
	if m == nil {
		return Title{}, false
	}
	id, err := strconv.Atoi(m[2])
	return Title{TMDB: id, Movie: m[1] == "m"}, err == nil && id > 0
}

// Subscribe asks to be told about new links under a pattern.
func (c *Client) Subscribe(ctx context.Context, pattern string) error {
	return c.tell(ctx, "/subscribe "+pattern, "subscribed to ")
}

// Unsubscribe stops that. A pattern the index does not hold is fine too.
func (c *Client) Unsubscribe(ctx context.Context, pattern string) error {
	return c.tell(ctx, "/unsubscribe "+pattern, "unsubscribed from ", "not found")
}

// tell sends a command and reports an answer that does not start as expected.
func (c *Client) tell(ctx context.Context, command string, expected ...string) error {
	reply, err := c.TG.TalkToBot(ctx, c.Bot, command, c.wait())
	if err != nil {
		return err
	}
	for _, prefix := range expected {
		if strings.HasPrefix(reply, prefix) {
			return nil
		}
	}
	return fmt.Errorf("the index answered: %s", firstLine(reply))
}

// parseNotice reads the links of an announcement.
func parseNotice(text string) ([]Entry, error) {
	entries, _, err := parseReply(strings.TrimPrefix(text, NoticePrefix))
	return entries, err
}
