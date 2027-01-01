package tgpool

import (
	"path/filepath"
	"testing"

	"github.com/Aryan-mor/kino/internal/actlog"
)

func TestAPostOfTheLibraryChannelIsNotedWithItsMessage(t *testing.T) {
	store, err := actlog.Open(filepath.Join(t.TempDir(), "activity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := newPool(nil, 1, nil)
	p.library = 55
	p.SetJournal(store)

	p.didPost(9, "edit caption", 12, nil)
	p.didID(9, "answer a person", "", nil)

	items, _, err := store.List("bot", 9, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := actlog.Post{ChannelID: 55, MessageID: 12}
	if len(items) != 2 || items[1].Post != want || items[1].Detail != "message 12" || items[0].Post != (actlog.Post{}) {
		t.Fatalf("items = %+v", items)
	}
}
