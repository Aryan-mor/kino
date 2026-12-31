package tgpool

import (
	"context"
	"errors"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func newMessage(id int, from int64, text string) *tg.UpdateNewMessage {
	return &tg.UpdateNewMessage{
		Message: &tg.Message{ID: id, PeerID: &tg.PeerUser{UserID: from}, Message: text}, Pts: id, PtsCount: 1,
	}
}

func openInbox(t *testing.T, dir string) (*inbox, *[]Private) {
	t.Helper()
	in := newInbox(9, dir)
	got := &[]Private{}
	in.listen(func(p Private) { *got = append(*got, p) })
	return in, got
}

// fakeUpdates answers the catch-up calls.
type fakeUpdates struct {
	state tg.UpdatesState
	diffs []tg.UpdatesDifferenceClass
	asked []int
}

func (f *fakeUpdates) UpdatesGetState(context.Context) (*tg.UpdatesState, error) {
	return &f.state, nil
}

func (f *fakeUpdates) UpdatesGetDifference(_ context.Context, r *tg.UpdatesGetDifferenceRequest) (tg.UpdatesDifferenceClass, error) {
	f.asked = append(f.asked, r.Pts)
	if len(f.diffs) == 0 {
		return nil, errors.New("asked too often")
	}
	next := f.diffs[0]
	f.diffs = f.diffs[1:]
	return next, nil
}

func TestInboxReadsPrivateMessagesOnly(t *testing.T) {
	in, got := openInbox(t, t.TempDir())
	in.handle(&tg.Updates{
		Users: []tg.UserClass{&tg.User{ID: 5, Username: "sam", AccessHash: 77}},
		Updates: []tg.UpdateClass{
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 1, PeerID: &tg.PeerChannel{ChannelID: 3}, Message: "post"}},
			newMessage(10, 5, "603"),
			&tg.UpdateNewMessage{Message: &tg.Message{ID: 11, Out: true, PeerID: &tg.PeerUser{UserID: 5}}, Pts: 11, PtsCount: 1},
			&tg.UpdateBotCallbackQuery{QueryID: 8, UserID: 5, MsgID: 10, Data: []byte("m:1:603")},
		},
	})
	in.handle(&tg.UpdateShortMessage{ID: 12, UserID: 5, Message: "short", Pts: 12, PtsCount: 1})
	in.handle(&tg.UpdateShort{Update: newMessage(12, 5, "short")})
	if len(*got) != 3 {
		t.Fatalf("got %+v", *got)
	}
	first, button, short := (*got)[0], (*got)[1], (*got)[2]
	if first.Username != "sam" || first.BotID != 9 || first.Text != "603" || button.Button != "m:1:603" || short.Text != "short" {
		t.Errorf("got %+v", *got)
	}
	if in.hash(5) != 77 {
		t.Errorf("the access hash was not kept")
	}
}

func TestInboxReadsWhatItMissed(t *testing.T) {
	dir := t.TempDir()
	in, got := openInbox(t, dir)
	first := &fakeUpdates{state: tg.UpdatesState{Pts: 10, Date: 1}}
	if err := in.catchUp(t.Context(), first); err != nil || len(*got) != 0 || len(first.asked) != 0 {
		t.Fatalf("the first run answered old messages: %+v, %v", *got, err)
	}
	if gap := in.handle(&tg.UpdateShort{Update: newMessage(11, 5, "a")}); gap {
		t.Error("the next message is not a gap")
	}
	if gap := in.handle(&tg.UpdateShort{Update: newMessage(13, 5, "c")}); !gap {
		t.Error("a skipped number is a gap")
	}

	again, late := openInbox(t, dir)
	missed := &fakeUpdates{diffs: []tg.UpdatesDifferenceClass{
		&tg.UpdatesDifferenceSlice{
			NewMessages:       []tg.MessageClass{newMessage(12, 5, "b").Message},
			IntermediateState: tg.UpdatesState{Pts: 12},
		},
		&tg.UpdatesDifference{NewMessages: []tg.MessageClass{newMessage(13, 5, "c").Message}, State: tg.UpdatesState{Pts: 13}},
	}}
	if err := again.catchUp(t.Context(), missed); err != nil {
		t.Fatal(err)
	}
	if len(*late) != 2 || (*late)[0].Text != "b" || (*late)[1].Text != "c" {
		t.Errorf("missed messages %+v", *late)
	}
	if len(missed.asked) != 2 || missed.asked[0] != 11 || missed.asked[1] != 12 {
		t.Errorf("asked from %v", missed.asked)
	}
	if again.state.Pts != 13 {
		t.Errorf("mark at %d", again.state.Pts)
	}
}

func TestInboxLeavesMessagesWhenNobodyListens(t *testing.T) {
	in := newInbox(9, t.TempDir())
	if in.handle(&tg.UpdateShort{Update: newMessage(1, 5, "a")}) || len(in.seen) != 0 {
		t.Error("a message was used up with nobody to answer it")
	}
}

func TestInboxDeliversInlineQueriesAndViaBot(t *testing.T) {
	in, got := openInbox(t, t.TempDir())
	in.handle(&tg.Updates{
		Users: []tg.UserClass{&tg.User{ID: 5, Username: "sam", AccessHash: 77}},
		Updates: []tg.UpdateClass{
			&tg.UpdateBotInlineQuery{QueryID: 101, UserID: 5, Query: "inception", Offset: ""},
			&tg.UpdateBotInlineQuery{QueryID: 102, UserID: 5, Query: "matrix", Offset: ""},
			&tg.UpdateNewMessage{
				Message: &tg.Message{ID: 20, PeerID: &tg.PeerUser{UserID: 5}, ViaBotID: 9, Message: "🎬 Inception (2010)\nhttps://www.themoviedb.org/movie/27205"},
				Pts:     20, PtsCount: 1,
			},
		},
	})
	if len(*got) != 3 {
		t.Fatalf("got %d updates, want 3: %+v", len(*got), *got)
	}
	q1, q2, msg := (*got)[0], (*got)[1], (*got)[2]
	if q1.InlineQueryID != 101 || q1.InlineQuery != "inception" || q1.Username != "sam" {
		t.Errorf("q1 = %+v", q1)
	}
	if q2.InlineQueryID != 102 || q2.InlineQuery != "matrix" {
		t.Errorf("q2 = %+v", q2)
	}
	if !msg.ViaBot || msg.MessageID != 20 {
		t.Errorf("msg = %+v", msg)
	}

	kb := inlineKeyboard([]Button{
		SwitchInlineButton("Search", "Inception"),
		{Text: "Confirm", Data: "cf:1"},
	})
	if len(kb.Rows) != 2 {
		t.Fatalf("rows = %d", len(kb.Rows))
	}
	sw, ok := kb.Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeSwitchInline)
	if !ok || !sw.SamePeer || sw.Query != "Inception" {
		t.Errorf("first button = %#v", kb.Rows[0].Buttons[0].Type)
	}
	if _, ok := kb.Rows[1].Buttons[0].Type.(*tg.InlineButtonTypeCallback); !ok {
		t.Errorf("second button = %#v", kb.Rows[1].Buttons[0].Type)
	}
}

func TestButtonsEditLeavesTheMarkupOutToRemoveTheKeyboard(t *testing.T) {
	peer := &tg.InputPeerUser{UserID: 5}
	edit := buttonsEdit(peer, 10, nil)
	edit.SetFlags()
	if _, ok := edit.GetReplyMarkup(); ok {
		t.Fatalf("markup should be left out: %+v", edit)
	}
	edit = buttonsEdit(peer, 10, []Button{{Text: "Confirm", Data: "cf:1"}})
	if _, ok := edit.GetReplyMarkup(); !ok {
		t.Fatalf("markup is missing: %+v", edit)
	}
}

func TestSentPrivateIDReadsAShortAnswer(t *testing.T) {
	if got := sentPrivateID(&tg.UpdateShortSentMessage{ID: 42}); got != 42 {
		t.Fatalf("id = %d, want 42", got)
	}
}

// oneMessage answers messages.getMessages with one message.
type oneMessage struct{ msg *tg.Message }

func (o oneMessage) Invoke(_ context.Context, _ bin.Encoder, out bin.Decoder) error {
	box, ok := out.(*tg.MessagesMessagesBox)
	if !ok {
		return errors.New("unexpected call")
	}
	box.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{o.msg}}
	return nil
}

func TestOnlyAMessageOfTheChatIsReadForAPerson(t *testing.T) {
	msg := &tg.Message{ID: 5, PeerID: &tg.PeerUser{UserID: 42}}
	b := &bot{api: tg.NewClient(oneMessage{msg}), st: BotStatus{Ready: true}}
	if got, err := b.chatMessage(t.Context(), 42, 5); err != nil || got != msg {
		t.Fatalf("own message: %v %v", got, err)
	}
	if got, err := b.chatMessage(t.Context(), 43, 5); err != nil || got != nil {
		t.Fatalf("another person's message: %v %v", got, err)
	}
}
