package tguser

import (
	"errors"
	"slices"
	"testing"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// channelOf answers like a channel that holds n matching messages, newest first. No page is longer
// than most, and the page number broken fails.
func channelOf(n, most, broken int, asked *[]int) func(int, int) ([]tg.MessageClass, int, error) {
	return func(offsetID, size int) ([]tg.MessageClass, int, error) {
		*asked = append(*asked, offsetID)
		if len(*asked) == broken {
			return nil, 0, errors.New("TIMEOUT")
		}
		if offsetID == 0 {
			offsetID = n + 1
		}
		var page []tg.MessageClass
		for id := offsetID - 1; id > 0 && len(page) < min(size, most); id-- {
			page = append(page, &tg.MessageEmpty{ID: id})
		}
		return page, n, nil
	}
}

func TestReadPages(t *testing.T) {
	for _, c := range []struct {
		name                      string
		held, most, broken, limit int
		got                       int
		offsets                   []int
		fails                     bool
	}{
		{"one page", 30, 100, 0, 1000, 30, []int{0}, false},
		{"nothing matches", 0, 100, 0, 1000, 0, []int{0}, false},
		{"past the first page", 230, 100, 0, 1000, 230, []int{0, 131, 31}, false},
		{"short pages are not the end", 230, 99, 0, 1000, 230, []int{0, 132, 33}, false},
		{"stops at the limit", 500, 100, 0, 120, 120, []int{0, 401}, false},
		{"a small limit", 500, 100, 0, 20, 20, []int{0}, false},
		{"a later page fails", 230, 100, 2, 1000, 100, []int{0, 131}, true},
		{"the first page fails", 230, 100, 1, 1000, 0, []int{0}, true},
	} {
		var asked []int
		msgs, err := readPages(c.limit, channelOf(c.held, c.most, c.broken, &asked))
		if len(msgs) != c.got || !slices.Equal(asked, c.offsets) || (err != nil) != c.fails {
			t.Errorf("%s: %d messages, offsets %v, %v", c.name, len(msgs), asked, err)
		}
	}
}

func TestAFloodWaitIsNotHiddenByEarlierPages(t *testing.T) {
	timeout, flood := errors.New("TIMEOUT"), tgerr.New(420, "FLOOD_WAIT_30")
	if !keepsRead(100, timeout) || keepsRead(0, timeout) || keepsRead(100, flood) {
		t.Fatal("only pages before a failure that is not a flood wait are kept")
	}
}
