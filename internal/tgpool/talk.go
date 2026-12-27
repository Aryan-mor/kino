package tgpool

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

// talkMu lets one conversation with an index bot run at a time, so a reply is never read by the
// wrong caller.
var talkMu sync.Mutex

// TalkToBot sends text to another bot from a connected library bot and returns that bot's first
// answer. The signed-in account is not used. It gives up after wait.
func (p *Pool) TalkToBot(ctx context.Context, username, text string, wait time.Duration) (string, error) {
	if p == nil {
		return "", errors.New("no bot is connected")
	}
	talkMu.Lock()
	defer talkMu.Unlock()
	b := p.readyBot()
	if b == nil {
		return "", errors.New("no bot is connected")
	}
	return b.talk(ctx, username, text, wait)
}

// TalkToBotAs is TalkToBot from one chosen library bot.
func (p *Pool) TalkToBotAs(ctx context.Context, botID int64, username, text string, wait time.Duration) (string, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return "", err
	}
	talkMu.Lock()
	defer talkMu.Unlock()
	return b.talk(ctx, username, text, wait)
}

// BotUserID is the Telegram id of the bot with a username, as one library bot sees it.
func (p *Pool) BotUserID(ctx context.Context, botID int64, username string) (int64, error) {
	b, err := p.findBot(botID)
	if err != nil {
		return 0, err
	}
	api, _, err := b.conn()
	if err != nil {
		return 0, err
	}
	in, err := resolveBot(ctx, api, username)
	if err != nil {
		return 0, err
	}
	return in.UserID, nil
}

// talk is one conversation with another bot. The caller holds talkMu.
func (b *bot) talk(ctx context.Context, username, text string, wait time.Duration) (string, error) {
	api, _, err := b.conn()
	if err != nil {
		return "", err
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	in, err := resolveBot(ctx, api, username)
	if err != nil {
		return "", err
	}
	// Telegram does not let a bot read a chat's history, so the answer is taken from the updates.
	replies, stop := b.inbox.expect(in.UserID)
	defer stop()
	sent, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer: in, Message: text, RandomID: int64(binary.LittleEndian.Uint64(raw[:])),
	})
	if err != nil {
		return "", err
	}
	return answerAfter(ctx, replies, sentPrivateID(sent), wait)
}

func resolveBot(ctx context.Context, api *tg.Client, username string) (*tg.InputPeerUser, error) {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(username, "@")})
	if err != nil {
		return nil, err
	}
	peer, ok := res.Peer.(*tg.PeerUser)
	if ok {
		for _, user := range res.Users {
			if u, ok := user.(*tg.User); ok && u.ID == peer.UserID && u.Bot {
				return &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}, nil
			}
		}
	}
	return nil, errors.New("that name is not a bot")
}

// answerAfter returns the first reply newer than the message that was sent. An older one answers a
// question that was given up on.
// shortcut: a late answer that arrives after the next question was sent still passes, because the
// index bot does not reply to the question; match on the reply-to id once it does.
func answerAfter(ctx context.Context, replies <-chan Private, sent int, wait time.Duration) (string, error) {
	timeout := time.After(wait)
	for {
		select {
		case reply := <-replies:
			if reply.MessageID > sent {
				return reply.Text, nil
			}
		case <-timeout:
			return "", errors.New("the bot did not answer")
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// ReadyBotIDs are the library bots that are connected.
func (p *Pool) ReadyBotIDs() []int64 {
	var out []int64
	for _, s := range p.slots {
		if b, ok := s.w.(*bot); ok {
			if _, _, err := b.conn(); err == nil {
				out = append(out, b.id)
			}
		}
	}
	return out
}

// BotReady reports that a library bot is connected.
func (p *Pool) BotReady(botID int64) bool {
	b, err := p.findBot(botID)
	if err != nil {
		return false
	}
	_, _, err = b.conn()
	return err == nil
}

func (p *Pool) readyBot() *bot {
	for _, s := range p.slots {
		b, ok := s.w.(*bot)
		if !ok {
			continue
		}
		if _, _, err := b.conn(); err == nil {
			return b
		}
	}
	return nil
}
