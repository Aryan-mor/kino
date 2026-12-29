package tguser

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// SearchHit is one file a global hashtag search returned.
type SearchHit struct {
	ChannelID  int64
	AccessHash int64
	MessageID  int
	Caption    string
	Size       int64
	Video      bool
	NoForward  bool
	// Duration is the running time in seconds, or zero when Telegram gave none.
	Duration int
	// Name is the file name when the message has one.
	Name string
	// DocID is the Telegram document id. A subtitle archive names the video by this id.
	DocID int64
	// Width and Height are the picture size Telegram stored on the video. Zero means unknown.
	Width, Height int
}

// TextPost is one channel post found by a text search. Links are the bot start URLs in it.
type TextPost struct {
	ChannelID  int64
	AccessHash int64
	MessageID  int
	Text       string
	Links      []string
}

// SearchHashtag searches every chat this account can see for query, which is a hashtag such as
// #tm_m_603. Only document files are returned. The library channel itself is left out.
func (m *Manager) SearchHashtag(ctx context.Context, query string) ([]SearchHit, error) {
	if m == nil || query == "" {
		return nil, nil
	}
	lv, err := m.pick(ctx)
	if err != nil {
		return nil, err
	}
	val, err := m.call(ctx, lv, func(ctx context.Context, api *tg.Client) (any, error) {
		res, err := api.MessagesSearchGlobal(ctx, &tg.MessagesSearchGlobalRequest{
			Q:          query,
			Filter:     &tg.InputMessagesFilterDocument{},
			OffsetPeer: &tg.InputPeerEmpty{},
			// A long series: the newest hits are episodes already held.
			Limit: 100,
		})
		if err != nil {
			return nil, err
		}
		channels := map[int64]int64{}
		for _, raw := range messageChats(res) {
			ch, ok := raw.(*tg.Channel)
			if ok {
				channels[ch.ID] = ch.AccessHash
			}
		}
		var hits []SearchHit
		for _, raw := range searchMessages(res) {
			msg, ok := raw.(*tg.Message)
			if !ok {
				continue
			}
			peer, ok := msg.PeerID.(*tg.PeerChannel)
			if !ok || peer.ChannelID == m.channelID {
				continue
			}
			post, ok := postFrom(msg)
			if !ok || post.Animated || post.Round {
				continue
			}
			hits = append(hits, hitFrom(peer.ChannelID, channels[peer.ChannelID], post))
		}
		lv.clock.hold(searchGap)
		return hits, nil
	})
	if err != nil {
		m.did(lv, "search", query, err)
		return nil, err
	}
	hits, _ := val.([]SearchHit)
	m.did(lv, "search", fmt.Sprintf("%s · %d", query, len(hits)), nil)
	return hits, nil
}

// hitFrom turns a file post of a channel into a search hit.
func hitFrom(channelID, accessHash int64, post Post) SearchHit {
	return SearchHit{
		ChannelID: channelID, AccessHash: accessHash,
		MessageID: post.ID, Caption: post.Caption, Name: post.Name, Size: post.Size, DocID: post.DocID,
		Video:     post.MIME == "video/mp4" || post.MIME == "video/x-matroska" || post.MIME == "video/webm" || post.Duration > 0,
		NoForward: post.NoForward, Duration: int(post.Duration.Seconds()),
		Width: post.Width, Height: post.Height,
	}
}

// searchPage is the most messages Telegram returns to one search.
const searchPage = 100

// readPages reads a search newest first until it has limit messages or all that match. fetch
// returns up to size messages older than offsetID, zero meaning from the newest, and how many match
// in all. A failed page is returned with the pages read before it.
func readPages(limit int, fetch func(offsetID, size int) ([]tg.MessageClass, int, error)) ([]tg.MessageClass, error) {
	var out []tg.MessageClass
	offset := 0
	for len(out) < limit {
		page, total, err := fetch(offset, min(limit-len(out), searchPage))
		if err != nil {
			return out, err
		}
		out = append(out, page...)
		// Telegram may send a short page while more match, so only the total says it is the end.
		if len(page) == 0 || len(out) >= total {
			break
		}
		offset = page[len(page)-1].GetID()
	}
	return out, nil
}

// searchTotal is how many messages match a search, of which res holds one page.
func searchTotal(res tg.MessagesMessagesClass) int {
	switch v := res.(type) {
	case *tg.MessagesMessagesSlice:
		return v.Count
	case *tg.MessagesChannelMessages:
		return v.Count
	default:
		return len(searchMessages(res))
	}
}

// keepsRead reports that the pages read before a failed one are still worth copying from. A flood
// wait is passed on instead, so that the search stops and waits it out.
func keepsRead(read int, err error) bool {
	_, flood := tgerr.AsFloodWait(err)
	return read > 0 && !flood
}

type channelPage struct {
	peer     *tg.InputPeerChannel
	messages []tg.MessageClass
	total    int
}

// SearchChannel searches one channel for query and returns its video and document files, reading
// as many pages as limit needs. It is the in-channel form of SearchHashtag.
func (m *Manager) SearchChannel(ctx context.Context, ref SourceRef, query string, limit int) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if m == nil || query == "" || (ref.ChannelID == 0 && ref.Username == "") {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	lv, err := m.pick(ctx)
	if err != nil {
		return nil, err
	}
	var peer *tg.InputPeerChannel
	messages, err := readPages(limit, func(offsetID, size int) ([]tg.MessageClass, int, error) {
		val, err := m.call(ctx, lv, func(ctx context.Context, api *tg.Client) (any, error) {
			found, err := lv.peer(ctx, api, ref)
			if err != nil {
				return nil, err
			}
			if found.ChannelID == m.channelID {
				return channelPage{}, nil
			}
			res, err := api.MessagesSearch(ctx, &tg.MessagesSearchRequest{
				Peer:     found,
				Q:        query,
				Filter:   &tg.InputMessagesFilterDocument{},
				OffsetID: offsetID,
				Limit:    size,
			})
			if err != nil {
				return nil, err
			}
			lv.clock.hold(searchGap)
			return channelPage{found, searchMessages(res), searchTotal(res)}, nil
		})
		page, _ := val.(channelPage)
		if page.peer != nil {
			peer = page.peer
		}
		return page.messages, page.total, err
	})
	if err != nil {
		m.did(lv, "search channel", query, err)
		if ctx.Err() != nil || !keepsRead(len(messages), err) {
			return nil, err
		}
	}
	var hits []SearchHit
	for _, raw := range messages {
		msg, ok := raw.(*tg.Message)
		if !ok {
			continue
		}
		post, ok := postFrom(msg)
		if !ok || post.Animated || post.Round {
			continue
		}
		hits = append(hits, hitFrom(peer.ChannelID, peer.AccessHash, post))
	}
	m.did(lv, "search channel", fmt.Sprintf("%s · %d", query, len(hits)), nil)
	return hits, nil
}

// SearchPosts searches one channel for text posts. News channels post a start link instead of a file.
func (m *Manager) SearchPosts(ctx context.Context, ref SourceRef, query string, limit int) ([]TextPost, error) {
	query = strings.TrimSpace(query)
	if m == nil || query == "" || (ref.ChannelID == 0 && ref.Username == "") {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	lv, err := m.pick(ctx)
	if err != nil {
		return nil, err
	}
	val, err := m.call(ctx, lv, func(ctx context.Context, api *tg.Client) (any, error) {
		peer, err := lv.peer(ctx, api, ref)
		if err != nil {
			return nil, err
		}
		res, err := api.MessagesSearch(ctx, &tg.MessagesSearchRequest{
			Peer:   peer,
			Q:      query,
			Filter: &tg.InputMessagesFilterEmpty{},
			Limit:  limit,
		})
		if err != nil {
			return nil, err
		}
		var posts []TextPost
		for _, raw := range searchMessages(res) {
			msg, ok := raw.(*tg.Message)
			if !ok || msg.ID == 0 {
				continue
			}
			links := StartURLs(msg.Message, append(textURL(msg), buttonURLs(msg)...))
			if strings.TrimSpace(msg.Message) == "" && len(links) == 0 {
				continue
			}
			posts = append(posts, TextPost{
				ChannelID: peer.ChannelID, AccessHash: peer.AccessHash,
				MessageID: msg.ID, Text: msg.Message, Links: links,
			})
		}
		lv.clock.hold(searchGap)
		return posts, nil
	})
	if err != nil {
		m.did(lv, "search posts", query, err)
		return nil, err
	}
	posts, _ := val.([]TextPost)
	m.did(lv, "search posts", fmt.Sprintf("%s · %d", query, len(posts)), nil)
	return posts, nil
}

func messageChats(res tg.MessagesMessagesClass) []tg.ChatClass {
	switch v := res.(type) {
	case *tg.MessagesMessages:
		return v.Chats
	case *tg.MessagesMessagesSlice:
		return v.Chats
	case *tg.MessagesChannelMessages:
		return v.Chats
	default:
		return nil
	}
}
