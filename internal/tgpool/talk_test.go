package tgpool

import (
	"context"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

func TestAnotherBotsAnswerGoesToTheCallThatWaits(t *testing.T) {
	in := newInbox(1, t.TempDir())
	replies, stop := in.expect(7)
	answer := func(id int, text string) {
		in.handle(&tg.UpdateShortMessage{UserID: 7, ID: id, Message: text})
	}

	// A person writes before anybody listens, while the bot is talking.
	person := &tg.UpdateShortMessage{UserID: 5, ID: 9, Message: "hi"}
	in.handle(person)

	answer(1, "added 1")
	if got := (<-replies).Text; got != "added 1" {
		t.Fatalf("got %q", got)
	}
	stop()

	// A late answer is not a person writing to this bot.
	var delivered []Private
	in.listen(func(p Private) { delivered = append(delivered, p) })
	answer(2, "late")
	in.handle(person)
	in.handle(person)
	if len(delivered) != 1 || delivered[0].Text != "hi" {
		t.Errorf("delivered %+v", delivered)
	}
}

func TestALateAnswerToAnEarlierQuestionIsSkipped(t *testing.T) {
	in := newInbox(1, t.TempDir())
	replies, stop := in.expect(7)
	defer stop()
	// The question that is waited on got the id 3.
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 2, Message: "late"})
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 4, Message: "answer"})
	got, err := answerAfter(context.Background(), replies, 3, time.Second)
	if err != nil || got != "answer" {
		t.Fatalf("got %q, %v", got, err)
	}
}
