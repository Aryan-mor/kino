package tgpool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/tguser"
)

const (
	// seenLimit is how many private message ids one bot remembers, so a message that arrives twice
	// is answered once.
	seenLimit = 500
	// gapDelay lets updates that arrive out of order settle before the missed ones are asked for.
	gapDelay = 2 * time.Second
	// floodTries is how many flood waits a post from a private chat sits out. Only the bot that got
	// the message can read the file, so there is no other bot to hand it to.
	floodTries = 3
)

// Private is what one person sent to one of the bots: a message, or a pressed button.
type Private struct {
	BotID     int64
	UserID    int64
	Username  string
	MessageID int
	ReplyTo   int
	Text      string
	// URLs are hidden text-url and button links on the message. The visible text may omit them.
	URLs []string
	// Video is nil when the message holds no video.
	Video *media.File
	// ViaBot is true when the message was sent via this bot's inline mode.
	ViaBot bool
	// QueryID and Button are set for a pressed button.
	QueryID int64
	Button  string
	// InlineQueryID and InlineQuery are set for an inline search (@bot query).
	InlineQueryID int64
	InlineQuery   string
	InlineOffset  string
}

// Button is one button under a bot's message. Data comes back in Private.Button.
// When SwitchInline is non-nil, pressing the button opens inline mode in the current chat
// with *SwitchInline prefilled as the query.
type Button struct {
	Text         string
	Data         string
	SwitchInline *string
}

// SwitchInlineButton returns a button that opens inline search in the current chat.
func SwitchInlineButton(text, query string) Button {
	q := query
	return Button{Text: text, SwitchInline: &q}
}

// InlineResult is one article result returned for an inline query.
type InlineResult struct {
	ID          string
	Title       string
	Description string
	ThumbURL    string
	MessageText string
}

// OnPrivate sets who answers the people that write to the bots, and reads what they wrote while
// nobody was listening. fn must not block.
func (p *Pool) OnPrivate(ctx context.Context, fn func(Private)) {
	for _, s := range p.slots {
		if b, ok := s.w.(*bot); ok {
			b.inbox.listen(fn)
			go b.catchUp(ctx, 0)
		}
	}
}

// OnNotice sets who hears the announcements one library bot gets from another bot, the messages
// that start with prefix. Call it before OnPrivate. fn must not block.
func (p *Pool) OnNotice(botID, from int64, prefix string, fn func(string)) error {
	b, err := p.findBot(botID)
	if err != nil {
		return err
	}
	b.inbox.announce(from, prefix, fn)
	return nil
}

// SendPrivate writes to a person as a bot and returns the id of the message, or 0 when Telegram
// does not report it. replyTo may be zero. It does not wait for the channel work of that bot.
func (p *Pool) SendPrivate(ctx context.Context, botID, userID int64, replyTo int, text string, buttons []Button) (int, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return 0, err
	}
	id, err := b.sendPrivate(ctx, userID, replyTo, text, buttons)
	p.didID(botID, "answer a person", "", err)
	return id, err
}

// SetPrivateButtons puts buttons under a message the bot already sent to a person. No buttons
// takes the keyboard away.
func (p *Pool) SetPrivateButtons(ctx context.Context, botID, userID int64, messageID int, buttons []Button) error {
	b, err := p.findBot(botID)
	if err != nil {
		return err
	}
	err = b.setPrivateButtons(ctx, userID, messageID, buttons)
	p.didID(botID, "put buttons under a file", "", err)
	return err
}

// CopyToUser forwards one library-channel message to a person and returns the private message id.
// buttons, when set, are put under that copy.
func (p *Pool) CopyToUser(ctx context.Context, botID, userID int64, channelMsg int, buttons []Button) (int, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return 0, err
	}
	id, err := b.copyToUser(ctx, userID, channelMsg, buttons)
	p.didID(botID, "send a file to a person", "", err)
	return id, err
}

// AnswerButton stops the waiting mark on a pressed button.
func (p *Pool) AnswerButton(ctx context.Context, botID, queryID int64) error {
	b, err := p.findBot(botID)
	if err != nil {
		return err
	}
	api, _, err := b.conn()
	if err != nil {
		return err
	}
	_, err = api.MessagesSetBotCallbackAnswer(ctx, &tg.MessagesSetBotCallbackAnswerRequest{QueryID: queryID})
	return err
}

// AnswerInline sends results for one inline search query.
func (p *Pool) AnswerInline(ctx context.Context, botID, queryID int64, results []InlineResult, cacheTime int) error {
	b, err := p.findBot(botID)
	if err != nil {
		return err
	}
	api, _, err := b.conn()
	if err != nil {
		return err
	}
	out := make([]tg.InputBotInlineResultClass, 0, len(results))
	for _, r := range results {
		item := &tg.InputBotInlineResult{
			ID:   r.ID,
			Type: "article",
			SendMessage: &tg.InputBotInlineMessageText{
				Message:   r.MessageText,
				NoWebpage: true,
			},
		}
		if r.Title != "" {
			item.SetTitle(r.Title)
		}
		if r.Description != "" {
			item.SetDescription(r.Description)
		}
		if r.ThumbURL != "" {
			item.SetThumb(tg.InputWebDocument{
				URL:      r.ThumbURL,
				MimeType: "image/jpeg",
			})
		}
		out = append(out, item)
	}
	_, err = api.MessagesSetInlineBotResults(ctx, &tg.MessagesSetInlineBotResultsRequest{
		QueryID:   queryID,
		Results:   out,
		CacheTime: cacheTime,
		Private:   true,
	})
	return err
}

// PrivateVideo reads a video again from the private chat with userID. For a message that answers a
// video, such as a question the bot asked about it, it reads that video. It is nil when there is none.
func (p *Pool) PrivateVideo(ctx context.Context, botID, userID int64, messageID int) (*media.File, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return nil, err
	}
	msg, err := b.chatMessage(ctx, userID, messageID)
	if err != nil || msg == nil {
		return nil, err
	}
	if v := videoOf(msg); v != nil {
		return v, nil
	}
	asked := replyID(msg.ReplyTo)
	if asked == 0 {
		return nil, nil
	}
	if msg, err = b.chatMessage(ctx, userID, asked); err != nil || msg == nil {
		return nil, err
	}
	return videoOf(msg), nil
}

// PrivateLinks reads the bot links of a message in the private chat with userID again.
func (p *Pool) PrivateLinks(ctx context.Context, botID, userID int64, messageID int) ([]string, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return nil, err
	}
	msg, err := b.chatMessage(ctx, userID, messageID)
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("%w: private message %d", ErrMessageGone, messageID)
	}
	return tguser.MessageStartURLs(msg), nil
}

// chatMessage reads a message of the private chat with userID, or nil when that chat has no such
// message. A bot numbers the messages of all its chats together, and a button's data can be forged,
// so an id from a person is only ever read this way.
func (b *bot) chatMessage(ctx context.Context, userID int64, messageID int) (*tg.Message, error) {
	msg, err := b.privateMessage(ctx, messageID)
	if err != nil || msg == nil {
		return nil, err
	}
	if peer, ok := msg.PeerID.(*tg.PeerUser); !ok || peer.UserID != userID {
		return nil, nil
	}
	return msg, nil
}

// PostPrivate posts a video from a private chat in the channel, from the bot that received it.
func (p *Pool) PostPrivate(ctx context.Context, botID int64, messageID int, caption string) (int, error) {
	var id int
	var err error
	for range floodTries {
		err = p.callOn(ctx, botID, func(b *bot) error {
			var err error
			id, err = b.postPrivate(ctx, messageID, caption)
			return err
		})
		if _, flood := tgerr.AsFloodWait(err); !flood {
			break
		}
	}
	p.didID(botID, "post a video from a person", fmt.Sprintf("message %d", messageID), err)
	return id, err
}

func (b *bot) postPrivate(ctx context.Context, messageID int, caption string) (int, error) {
	msg, err := b.privateMessage(ctx, messageID)
	if err != nil {
		return 0, err
	}
	doc := documentOf(msg)
	if doc == nil {
		return 0, fmt.Errorf("%w: private message %d", ErrMessageGone, messageID)
	}
	return b.postDocument(ctx, doc, caption)
}

func (b *bot) privateMessage(ctx context.Context, messageID int) (*tg.Message, error) {
	api, _, err := b.conn()
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: messageID}})
	if err != nil {
		return nil, fmt.Errorf("messages.getMessages: %w", err)
	}
	for _, raw := range rawMessages(res) {
		if msg, ok := raw.(*tg.Message); ok && msg.ID == messageID {
			return msg, nil
		}
	}
	return nil, nil
}

func (b *bot) copyToUser(ctx context.Context, userID int64, channelMsg int, buttons []Button) (int, error) {
	api, channel, err := b.conn()
	if err != nil {
		return 0, err
	}
	rid, err := randomID()
	if err != nil {
		return 0, err
	}
	res, err := api.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
		FromPeer:   &tg.InputPeerChannel{ChannelID: channel.ChannelID, AccessHash: channel.AccessHash},
		ToPeer:     &tg.InputPeerUser{UserID: userID, AccessHash: b.inbox.hash(userID)},
		ID:         []int{channelMsg},
		RandomID:   []int64{rid},
		DropAuthor: true,
	})
	if err != nil {
		return 0, err
	}
	id := sentPrivateID(res)
	if id == 0 {
		return 0, errors.New("telegram did not report the private message id")
	}
	if len(buttons) == 0 {
		return id, nil
	}
	return id, b.setPrivateButtons(ctx, userID, id, buttons)
}

func (b *bot) setPrivateButtons(ctx context.Context, userID int64, messageID int, buttons []Button) error {
	api, _, err := b.conn()
	if err != nil {
		return err
	}
	edit := buttonsEdit(&tg.InputPeerUser{UserID: userID, AccessHash: b.inbox.hash(userID)}, messageID, buttons)
	if _, err := api.MessagesEditMessage(ctx, edit); err != nil && !tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
		return err
	}
	return nil
}

// buttonsEdit changes the keyboard of a message. To remove one, the markup has to be left out:
// Telegram does not take an empty keyboard for that.
func buttonsEdit(peer tg.InputPeerClass, messageID int, buttons []Button) *tg.MessagesEditMessageRequest {
	edit := &tg.MessagesEditMessageRequest{Peer: peer, ID: messageID}
	if len(buttons) > 0 {
		edit.SetReplyMarkup(inlineKeyboard(buttons))
	}
	return edit
}

func sentPrivateID(res tg.UpdatesClass) int {
	var updates []tg.UpdateClass
	switch v := res.(type) {
	case *tg.UpdateShortSentMessage:
		return v.ID
	case *tg.Updates:
		updates = v.Updates
	case *tg.UpdatesCombined:
		updates = v.Updates
	}
	for _, u := range updates {
		switch n := u.(type) {
		case *tg.UpdateNewMessage:
			if m, ok := n.Message.(*tg.Message); ok {
				return m.ID
			}
		case *tg.UpdateMessageID:
			return n.ID
		}
	}
	return 0
}

func (b *bot) sendPrivate(ctx context.Context, userID int64, replyTo int, text string, buttons []Button) (int, error) {
	api, _, err := b.conn()
	if err != nil {
		return 0, err
	}
	id, err := randomID()
	if err != nil {
		return 0, err
	}
	req := &tg.MessagesSendMessageRequest{
		Peer:      &tg.InputPeerUser{UserID: userID, AccessHash: b.inbox.hash(userID)},
		Message:   text,
		NoWebpage: true,
		RandomID:  id,
	}
	if replyTo > 0 {
		req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: replyTo})
	}
	if len(buttons) > 0 {
		req.SetReplyMarkup(inlineKeyboard(buttons))
	}
	res, err := api.MessagesSendMessage(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("messages.sendMessage: %w", err)
	}
	return sentPrivateID(res), nil
}

// inlineKeyboard puts each button on its own row, because a film title is long.
func inlineKeyboard(buttons []Button) *tg.ReplyInlineMarkup {
	markup := &tg.ReplyInlineMarkup{}
	for _, button := range buttons {
		var btype tg.InlineButtonTypeClass
		if button.SwitchInline != nil {
			btype = &tg.InlineButtonTypeSwitchInline{SamePeer: true, Query: *button.SwitchInline}
		} else {
			btype = &tg.InlineButtonTypeCallback{Data: []byte(button.Data)}
		}
		markup.Rows = append(markup.Rows, tg.KeyboardInlineButtonRow{Buttons: []tg.KeyboardInlineButton{{
			Text: button.Text,
			Type: btype,
		}}})
	}
	return markup
}

// videoOf reads the video of a private message, or nil. A chat with a bot has no channel id.
func videoOf(m *tg.Message) *media.File {
	f := fileFromMessage(m, 0, false)
	if f == nil || naming.Section(f.FileName, f.Caption, f.MIME) == naming.SectionMusic {
		return nil
	}
	return f
}

// updateState is how far a bot has read its private messages. Telegram counts them with pts.
type updateState struct {
	Pts  int `json:"pts"`
	Qts  int `json:"qts"`
	Date int `json:"date"`
}

// inbox reads the private side of a bot's updates. Posts in channels are ignored, because the
// library reads those itself.
type inbox struct {
	botID int64
	path  string

	mu     sync.Mutex
	fn     func(Private)
	state  updateState
	seen   []int
	hashes map[int64]int64
	// bots are the bots this one has written to. What they write is never a person's message, and it
	// goes to the call that waits for it, if one does.
	bots map[int64]chan Private
	// notices hear what another bot writes on its own, by the id of that bot.
	notices map[int64]noticeFrom

	// catching lets one catch-up run at a time.
	catching sync.Mutex
}

func newInbox(botID int64, sessionDir string) *inbox {
	return &inbox{
		botID:  botID,
		path:   filepath.Join(sessionDir, fmt.Sprintf("%d.updates.json", botID)),
		hashes: map[int64]int64{},
		bots:   map[int64]chan Private{},

		notices: map[int64]noticeFrom{},
	}
}

type noticeFrom struct {
	prefix string
	fn     func(string)
}

// announce makes the messages of another bot that start with prefix go to fn. They are never taken
// for the answer to a question, nor for what a person wrote.
func (in *inbox) announce(botID int64, prefix string, fn func(string)) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.notices[botID] = noticeFrom{prefix, fn}
	if _, known := in.bots[botID]; !known {
		in.bots[botID] = nil
	}
}

// expect makes the messages of another bot go to the returned channel, until stop is called.
func (in *inbox) expect(botID int64) (replies <-chan Private, stop func()) {
	// Room for late answers to earlier questions, so they do not push out the one waited for.
	ch := make(chan Private, 8)
	in.mu.Lock()
	defer in.mu.Unlock()
	in.bots[botID] = ch
	return ch, func() {
		in.mu.Lock()
		defer in.mu.Unlock()
		in.bots[botID] = nil
	}
}

func (in *inbox) talking() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.bots) > 0
}

func (in *inbox) listen(fn func(Private)) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.fn = fn
}

func (in *inbox) listening() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.fn != nil
}

func (in *inbox) hash(userID int64) int64 {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.hashes[userID]
}

// deliver hands over one message or button, once.
func (in *inbox) deliver(p Private) {
	p.BotID = in.botID
	in.mu.Lock()
	fn := in.fn
	reply, fromBot := in.bots[p.UserID]
	if n, ok := in.notices[p.UserID]; ok && strings.HasPrefix(p.Text, n.prefix) {
		repeated := in.known(p.MessageID)
		in.mu.Unlock()
		if !repeated {
			n.fn(p.Text)
		}
		return
	}
	// With nobody listening yet, a person's message is not marked as seen: the catch-up hands it over.
	if fn == nil && !fromBot {
		in.mu.Unlock()
		return
	}
	repeated := p.QueryID == 0 && p.InlineQueryID == 0 && in.known(p.MessageID)
	in.mu.Unlock()
	if fromBot {
		if !repeated && p.Text != "" {
			select {
			case reply <- p:
			default: // Nobody waits, or the channel is full.
			}
		}
		return
	}
	if !repeated {
		fn(p)
	}
}

func (in *inbox) known(messageID int) bool {
	for _, id := range in.seen {
		if id == messageID {
			return true
		}
	}
	in.seen = append(in.seen, messageID)
	if len(in.seen) > seenLimit {
		in.seen = in.seen[len(in.seen)-seenLimit:]
	}
	return false
}

// users keeps the access hashes that come with a batch, and returns the usernames.
func (in *inbox) users(list []tg.UserClass) map[int64]string {
	names := map[int64]string{}
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, raw := range list {
		if u, ok := raw.(*tg.User); ok {
			names[u.ID] = u.Username
			if u.AccessHash != 0 {
				in.hashes[u.ID] = u.AccessHash
			}
		}
	}
	return names
}

// advance moves the mark past one update. gap is true when updates before it were missed.
func (in *inbox) advance(pts, count int) (gap bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.state.Pts == 0 || pts <= in.state.Pts {
		return false
	}
	if in.state.Pts+count != pts {
		return true
	}
	in.state.Pts = pts
	in.save()
	return false
}

func (in *inbox) setState(s updateState) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.state = s
	in.save()
}

// save writes the mark. Losing it only means the messages sent while the service was off are not
// read, so an error is not worth stopping for.
func (in *inbox) save() {
	if raw, err := json.Marshal(in.state); err == nil {
		_ = os.WriteFile(in.path, raw, 0o600)
	}
}

// restore reads the mark of an earlier run. ok is false on the first run.
func (in *inbox) restore() (updateState, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.state.Pts > 0 {
		return in.state, true
	}
	raw, err := os.ReadFile(in.path)
	if err != nil || json.Unmarshal(raw, &in.state) != nil {
		return updateState{}, false
	}
	return in.state, in.state.Pts > 0
}

// handle reads one batch of updates. It reports whether earlier updates were missed. With nobody
// listening the batch is left alone, and the first catch-up reads it.
func (in *inbox) handle(u tg.UpdatesClass) (gap bool) {
	if !in.listening() && !in.talking() {
		return false
	}
	switch v := u.(type) {
	case *tg.Updates:
		return in.batch(v.Updates, v.Users)
	case *tg.UpdatesCombined:
		return in.batch(v.Updates, v.Users)
	case *tg.UpdateShort:
		return in.batch([]tg.UpdateClass{v.Update}, nil)
	case *tg.UpdateShortMessage:
		if !v.Out {
			in.deliver(Private{UserID: v.UserID, MessageID: v.ID, Text: v.Message, ReplyTo: replyID(v.ReplyTo)})
		}
		return in.advance(v.Pts, v.PtsCount)
	case *tg.UpdatesTooLong:
		return true
	}
	return false
}

func (in *inbox) batch(updates []tg.UpdateClass, users []tg.UserClass) (gap bool) {
	names := in.users(users)
	for _, u := range updates {
		switch v := u.(type) {
		case *tg.UpdateNewMessage:
			in.message(v.Message, names)
			gap = in.advance(v.Pts, v.PtsCount) || gap
		case *tg.UpdateBotCallbackQuery:
			in.deliver(Private{
				UserID: v.UserID, Username: names[v.UserID], MessageID: v.MsgID, QueryID: v.QueryID, Button: string(v.Data),
			})
		case *tg.UpdateBotInlineQuery:
			in.deliver(Private{
				UserID: v.UserID, Username: names[v.UserID], InlineQueryID: v.QueryID, InlineQuery: v.Query, InlineOffset: v.Offset,
			})
		}
	}
	return gap
}

func (in *inbox) message(raw tg.MessageClass, names map[int64]string) {
	m, ok := raw.(*tg.Message)
	if !ok || m.Out {
		return
	}
	peer, ok := m.PeerID.(*tg.PeerUser)
	if !ok {
		return
	}
	in.deliver(Private{
		UserID: peer.UserID, Username: names[peer.UserID], MessageID: m.ID,
		ReplyTo: replyID(m.ReplyTo), Text: m.Message, URLs: tguser.MessageStartURLs(m), Video: videoOf(m),
		ViaBot: in.botID != 0 && m.ViaBotID == in.botID,
	})
}

func replyID(h tg.MessageReplyHeaderClass) int {
	if v, ok := h.(*tg.MessageReplyHeader); ok {
		return v.ReplyToMsgID
	}
	return 0
}

// updatesAPI is the part of Telegram the catch-up needs.
type updatesAPI interface {
	UpdatesGetState(ctx context.Context) (*tg.UpdatesState, error)
	UpdatesGetDifference(ctx context.Context, req *tg.UpdatesGetDifferenceRequest) (tg.UpdatesDifferenceClass, error)
}

// catchUp reads the private messages that came in while the bot was away. The first run only
// notes where the bot is, so an old chat is not answered.
func (in *inbox) catchUp(ctx context.Context, api updatesAPI) error {
	in.catching.Lock()
	defer in.catching.Unlock()
	state, ok := in.restore()
	if !ok {
		now, err := api.UpdatesGetState(ctx)
		if err != nil {
			return fmt.Errorf("updates.getState: %w", err)
		}
		in.setState(updateState{Pts: now.Pts, Qts: now.Qts, Date: now.Date})
		return nil
	}
	for {
		diff, err := api.UpdatesGetDifference(ctx, &tg.UpdatesGetDifferenceRequest{Pts: state.Pts, Qts: state.Qts, Date: state.Date})
		if err != nil {
			return fmt.Errorf("updates.getDifference: %w", err)
		}
		next, more, err := in.apply(state, diff)
		if err != nil {
			return err
		}
		in.setState(next)
		if !more {
			return nil
		}
		state = next
	}
}

func (in *inbox) apply(state updateState, diff tg.UpdatesDifferenceClass) (next updateState, more bool, err error) {
	switch v := diff.(type) {
	case *tg.UpdatesDifferenceEmpty:
		state.Date = v.Date
		return state, false, nil
	case *tg.UpdatesDifferenceTooLong:
		state.Pts = v.Pts
		return state, true, nil
	case *tg.UpdatesDifference:
		in.missed(v.NewMessages, v.OtherUpdates, v.Users)
		return updateState{Pts: v.State.Pts, Qts: v.State.Qts, Date: v.State.Date}, false, nil
	case *tg.UpdatesDifferenceSlice:
		in.missed(v.NewMessages, v.OtherUpdates, v.Users)
		s := v.IntermediateState
		return updateState{Pts: s.Pts, Qts: s.Qts, Date: s.Date}, true, nil
	}
	return state, false, errors.New("unknown updates.getDifference answer")
}

func (in *inbox) missed(messages []tg.MessageClass, other []tg.UpdateClass, users []tg.UserClass) {
	names := in.users(users)
	for _, m := range messages {
		in.message(m, names)
	}
	for _, u := range other {
		if v, ok := u.(*tg.UpdateBotCallbackQuery); ok {
			in.batch([]tg.UpdateClass{v}, users)
		}
	}
}

// Handle receives what Telegram pushes. It must return quickly, because it runs where the answers
// to the bot's own calls are read.
func (b *bot) Handle(ctx context.Context, u tg.UpdatesClass) error {
	if b.inbox.handle(u) {
		go b.catchUp(ctx, gapDelay)
	}
	return nil
}

func (b *bot) catchUp(ctx context.Context, wait time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	api, _, err := b.conn()
	if err != nil || !b.inbox.listening() {
		return
	}
	if err := b.inbox.catchUp(ctx, api); err != nil && ctx.Err() == nil {
		b.log.Warn("cannot read missed private messages", "err", err)
	}
}
