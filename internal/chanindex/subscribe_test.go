package chanindex

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type answers string

func (a answers) TalkToBot(context.Context, string, string, time.Duration) (string, error) {
	return string(a), nil
}

func TestParseNotice(t *testing.T) {
	got := ParseNotice(NoticePrefix + "\nhttps://t.me/films direct-file news 1200 Films 2024\n" +
		"c/99 news 5\nhttps://t.me/+AbC direct-file 0 Private\nhttps://t.me/bare 7\nUnsubscribe news")
	want := "[{@films [direct-file news]} {c/99 [news]} {+AbC [direct-file]}]"
	if fmt.Sprint(got) != want {
		t.Fatalf("got %v, want %s", got, want)
	}
}

func TestSubscribeReadsTheAnswer(t *testing.T) {
	ctx := context.Background()
	if err := (&Client{TG: answers("ok news")}).Subscribe(ctx, "news"); err != nil {
		t.Fatal(err)
	}
	if err := (&Client{TG: answers("no")}).Unsubscribe(ctx, "news"); err != nil {
		t.Fatal(err)
	}
	if err := (&Client{TG: answers("limited")}).Subscribe(ctx, "news"); !errors.Is(err, ErrLimited) {
		t.Fatalf("err %v", err)
	}
}
