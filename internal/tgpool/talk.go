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
	api, _, err := b.conn()
	if err != nil {
		return "", err
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(username, "@")})
	if err != nil {
		return "", err
	}
	peer, ok := res.Peer.(*tg.PeerUser)
	if !ok {
		return "", errors.New("that name is not a bot")
	}
	var in *tg.InputPeerUser
	for _, user := range res.Users {
		u, ok := user.(*tg.User)
		if !ok || u.ID != peer.UserID {
			continue
		}
		if !u.Bot {
			return "", errors.New("that name is not a bot")
		}
		in = &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
		break
	}
	if in == nil {
		return "", errors.New("that name is not a bot")
	}
	// Telegram does not let a bot read a chat's history, so the answer is taken from the updates.
	replies, stop := b.inbox.expect(peer.UserID)
	defer stop()
	sent, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer: in, Message: text, RandomID: int64(binary.LittleEndian.Uint64(raw[:])),
	})
	if err != nil {
		return "", err
	}
	return answerAfter(ctx, replies, sentPrivateID(sent), wait)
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
