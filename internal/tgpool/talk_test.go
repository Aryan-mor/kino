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

// A notice that arrives while a question is open is neither its answer nor a person writing.
func TestANoticeIsNotTakenForAnAnswer(t *testing.T) {
	in := newInbox(1, t.TempDir())
	var notices, people []string
	in.announce(7, "new links:", func(text string) { notices = append(notices, text) })
	in.listen(func(p Private) { people = append(people, p.Text) })
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 1, Message: "new links:\na"})
	replies, stop := in.expect(7)
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 2, Message: "new links:\nb"})
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 3, Message: "none"})
	if got := (<-replies).Text; got != "none" {
		t.Errorf("answer %q", got)
	}
	stop()
	in.handle(&tg.UpdateShortMessage{UserID: 7, ID: 3, Message: "new links:\nrepeated"})
	if len(notices) != 2 || len(people) != 0 {
		t.Errorf("notices %q, people %q", notices, people)
	}
}
