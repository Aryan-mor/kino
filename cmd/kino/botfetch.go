package main

import (
	"context"
	"fmt"

	"github.com/Aryan-mor/kino/internal/botinbox"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tguser"
)

// linkFetch opens a bot link with the signed-in account, stages each file in the library
// channel, copies it to the person, then deletes the staging post.
type linkFetch struct {
	users    *tguser.Manager
	pool     *tgpool.Pool
	cat      *catalog.Catalog
	resolver *newsfeed.Resolver
	turn     *newsfeed.Turn
}

func (f *linkFetch) Open(ctx context.Context, botID, userID int64, url string) ([]botinbox.Fetched, error) {
	if f == nil || f.users == nil || f.resolver == nil || f.resolver.Eng == nil {
		return nil, fmt.Errorf("a signed-in Telegram account is needed to open that link")
	}
	unlock, err := f.turn.Inbox(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if signedIn(f.users, userID) {
		ctx = tguser.WithUser(ctx, userID)
	}
	posts, err := f.resolver.OpenFiles(ctx, url)
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, p := range posts {
		if p.ID != 0 {
			ids = append(ids, p.ID)
		}
	}
	channelIDs, err := f.users.ForwardSavedIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(channelIDs) == 0 {
		return nil, fmt.Errorf("the file did not land in the library channel")
	}
	for _, id := range channelIDs {
		if err := f.cat.HoldMsg(ctx, id); err != nil {
			_ = f.dropHeld(ctx, channelIDs)
			return nil, err
		}
	}
	var out []botinbox.Fetched
	var firstErr error
	for _, id := range channelIDs {
		got, err := f.deliver(ctx, botID, userID, id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, got)
	}
	if err := f.dropHeld(ctx, channelIDs); err != nil && firstErr == nil {
		firstErr = err
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, firstErr
}

func (f *linkFetch) deliver(ctx context.Context, botID, userID int64, channelID int) (botinbox.Fetched, error) {
	msgs, err := f.pool.Messages(ctx, []int{channelID})
	if err != nil {
		return botinbox.Fetched{}, err
	}
	video := len(msgs) > 0 && msgs[0].File != nil && naming.Section(msgs[0].File.FileName, msgs[0].File.Caption, msgs[0].File.MIME) != naming.SectionMusic
	privateID, err := f.pool.CopyToUser(ctx, botID, userID, channelID, nil)
	if err != nil {
		return botinbox.Fetched{}, err
	}
	got := botinbox.Fetched{MessageID: privateID}
	if !video {
		return got, nil
	}
	if err := f.pool.SetPrivateButtons(ctx, botID, userID, privateID, []tgpool.Button{botinbox.IndexButton(privateID)}); err != nil {
		return got, err
	}
	file, err := f.pool.PrivateVideo(ctx, botID, userID, privateID)
	if err != nil {
		return got, err
	}
	got.Video = file
	if got.Video == nil && msgs[0].File != nil {
		cp := *msgs[0].File
		cp.MessageID = privateID
		got.Video = &cp
	}
	return got, nil
}

func (f *linkFetch) dropHeld(ctx context.Context, ids []int) error {
	if err := f.pool.DeleteMessages(ctx, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if err := f.cat.ReleaseMsg(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func clearHeld(ctx context.Context, cat *catalog.Catalog, pool *tgpool.Pool) error {
	ids, err := cat.HeldMsgs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	if pool != nil {
		if err := pool.DeleteMessages(ctx, ids); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := cat.ReleaseMsg(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
