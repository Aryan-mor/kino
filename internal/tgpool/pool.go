// Package tgpool spreads Telegram reads over a pool of bots.
//
// Every 1 MiB block is scheduled on its own, so adding bots adds parallel download
// capacity to a single stream. A bot in flood wait is benched and others carry on.
package tgpool

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/Aryan-mor/kino/internal/actlog"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/tguser"
)

const (
	maxAttempts      = 6
	accessBenchTime  = 10 * time.Minute
	acquirePollDelay = 25 * time.Millisecond
	floodMargin      = time.Second
	warmBytes        = 4096
	// botReadGap is the rest after a file-block read. Playback stays usable.
	botReadGap = 500 * time.Millisecond
	// sparseGap is the rest after a subtitle-index read. Those reads are a kilobyte, not a
	// whole block, and a movie needs thousands of them. The long playback rest would turn
	// that into hours. Playback bots are still kept aside, because this is not botReadGap.
	sparseGap = time.Millisecond
	// PlaybackBots is how many bots only read while something plays. One live stream needs about three.
	PlaybackBots = 3
	// botAPIGap is the rest after a channel call (history, send, forward, delete).
	// Those are what made the bots answer FLOOD_WAIT every minute. One bot runs
	// one of them at a time, then waits.
	botAPIGap = 3 * time.Second
)

// ErrNoMirrorAccess means the bot is not an admin that can post in the other channel.
var ErrNoMirrorAccess = errors.New("bot cannot post in that channel")

// ErrMessageGone means the message no longer holds the expected document.
var ErrMessageGone = errors.New("message no longer holds this document")

// BotStatus describes one bot for the check command and for logs.
type BotStatus struct {
	ID           int64
	Username     string
	Ready        bool
	Err          error
	ChannelTitle string
	IsAdmin      bool
	InlineReady  bool
}

// worker is one bot connection. The interface lets tests replace Telegram.
type worker interface {
	settled() <-chan struct{}
	status() BotStatus
	getBlock(ctx context.Context, messageID int, docID, offset int64, limit int) ([]byte, error)
	messages(ctx context.Context, ids []int) ([]media.Message, error)
	thumbnail(ctx context.Context, messageID int) ([]byte, error)
	invalidate(messageID int)
	sendDocument(ctx context.Context, name, caption string, data []byte, replyTo int) (int, error)
	deleteMessages(ctx context.Context, ids []int) error
}

type slot struct {
	w          worker
	inflight   int
	floodUntil time.Time
	benchUntil time.Time
	gapUntil   time.Time
	calls      int64
	floods     int64
	// Counters of this bot, since the service started. Each bot is counted on its own.
	reads     int64
	readBytes int64
	writes    int64
	failures  int64
	lastUnix  int64
}

// BotStats counts the work done by one bot since the service started.
type BotStats struct {
	ID int64
	// Calls is every call that worked: Reads plus Writes.
	Calls int64
	// Reads are file blocks read, and ReadBytes is their size.
	Reads     int64
	ReadBytes int64
	// Writes are the other channel calls: send, edit, copy, delete, look up messages.
	Writes int64
	// Failures are calls that Telegram refused, not counting flood waits, which are in Floods.
	Failures int64
	Floods   int64
	// LastUnix is when the bot last finished a call, and zero when it has not yet.
	LastUnix int64
	// WaitUntilUnix is when the bot may work again after a flood wait or a bench, and zero when it is free.
	WaitUntilUnix int64
	Running       int
}

// Pool schedules calls across bots.
type Pool struct {
	mu          sync.Mutex
	slots       []*slot
	concurrency int
	next        int
	log         *slog.Logger
	journal     actlog.Journal
	// library is the id of the library channel, for the links of the journal.
	library int64
	playing func() bool
	start   func(context.Context)
	// denied remembers, per other channel, the bots that could not post there and until when.
	denied map[int64]map[int64]time.Time
}

// SetJournal records what each bot does. Nil turns that off.
func (p *Pool) SetJournal(j actlog.Journal) {
	if p == nil {
		return
	}
	p.journal = j
}

func newPool(workers []worker, concurrency int, log *slog.Logger) *Pool {
	p := &Pool{concurrency: concurrency, log: log}
	for _, w := range workers {
		p.slots = append(p.slots, &slot{w: w})
	}
	return p
}

// Start connects the bots. It returns at once.
func (p *Pool) Start(ctx context.Context) {
	if p.start != nil {
		p.start(ctx)
	}
}

// WaitSettled waits until every bot has connected or failed, or ctx ends.
func (p *Pool) WaitSettled(ctx context.Context) {
	for _, s := range p.slots {
		select {
		case <-s.w.settled():
		case <-ctx.Done():
			return
		}
	}
}

// Statuses returns the state of every bot.
func (p *Pool) Statuses() []BotStatus {
	out := make([]BotStatus, 0, len(p.slots))
	for _, s := range p.slots {
		out = append(out, s.w.status())
	}
	return out
}

// Stats returns per-bot counters.
func (p *Pool) Stats() []BotStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]BotStats, 0, len(p.slots))
	for _, s := range p.slots {
		var wait time.Time
		if s.floodUntil.After(wait) {
			wait = s.floodUntil
		}
		if s.benchUntil.After(wait) {
			wait = s.benchUntil
		}
		st := BotStats{
			ID: s.w.status().ID, Calls: s.calls, Reads: s.reads, ReadBytes: s.readBytes, Writes: s.writes,
			Failures: s.failures, Floods: s.floods, LastUnix: s.lastUnix, Running: s.inflight,
		}
		if wait.After(time.Now()) {
			st.WaitUntilUnix = wait.Unix()
		}
		out = append(out, st)
	}
	return out
}

// addBytes counts what a worker just read.
func (p *Pool) addBytes(w worker, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.slots {
		if s.w == w {
			s.readBytes += int64(n)
			return
		}
	}
}

// ReadyCount returns how many bots can serve requests.
func (p *Pool) ReadyCount() int {
	n := 0
	for _, s := range p.slots {
		if s.w.status().Ready {
			n++
		}
	}
	return n
}

// FetchBlock returns one block of a document. Only the last block may be short.
func (p *Pool) FetchBlock(ctx context.Context, messageID int, docID, block, size int64) ([]byte, error) {
	offset := block * media.BlockSize
	want := min(media.BlockSize, size-offset)
	if want <= 0 {
		return nil, fmt.Errorf("block %d is past the end of a %d byte file", block, size)
	}
	buf := make([]byte, 0, want)
	for int64(len(buf)) < want {
		off := offset + int64(len(buf))
		limit := int(media.BlockSize - off%media.BlockSize)
		var data []byte
		err := p.call(ctx, messageID, func(w worker) error {
			var err error
			data, err = w.getBlock(ctx, messageID, docID, off, limit)
			if err == nil {
				p.addBytes(w, len(data))
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("telegram returned no data at offset %d of message %d", off, messageID)
		}
		buf = append(buf, data...)
	}
	return buf[:want], nil
}

// inChannel reads a channel other than the one the bots were started for.
type inChannel interface {
	messagesIn(ctx context.Context, channelID int64, ids []int) ([]media.Message, error)
	getBlockIn(ctx context.Context, channelID int64, messageID int, docID, offset int64, limit int) ([]byte, error)
}

// FetchIn returns one block from channelID. Channel 0 is the main channel.
func (p *Pool) FetchIn(ctx context.Context, channelID int64, messageID int, docID, block, size int64) ([]byte, error) {
	offset := block * media.BlockSize
	want := min(media.BlockSize, size-offset)
	if want <= 0 {
		return nil, fmt.Errorf("block %d is past the end of a %d byte file", block, size)
	}
	buf := make([]byte, 0, want)
	for int64(len(buf)) < want {
		off := offset + int64(len(buf))
		limit := int(media.BlockSize - off%media.BlockSize)
		var data []byte
		err := p.call(ctx, messageID, func(w worker) error {
			in, ok := w.(inChannel)
			if !ok {
				return errors.New("this bot cannot read another channel")
			}
			var err error
			data, err = in.getBlockIn(ctx, channelID, messageID, docID, off, limit)
			if err == nil {
				p.addBytes(w, len(data))
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("telegram returned no data at offset %d of message %d", off, messageID)
		}
		buf = append(buf, data...)
	}
	return buf[:want], nil
}

// MessagesIn looks up message ids in channelID. Videos and photos sent as files are returned.
func (p *Pool) MessagesIn(ctx context.Context, channelID int64, ids []int) ([]media.Message, error) {
	var out []media.Message
	err := p.callAPI(ctx, 0, func(w worker) error {
		in, ok := w.(inChannel)
		if !ok {
			return errors.New("this bot cannot read another channel")
		}
		var err error
		out, err = in.messagesIn(ctx, channelID, ids)
		return err
	})
	return out, err
}

// Messages looks up message ids in the channel.
func (p *Pool) Messages(ctx context.Context, ids []int) ([]media.Message, error) {
	var out []media.Message
	err := p.callAPI(ctx, 0, func(w worker) error {
		var err error
		out, err = w.messages(ctx, ids)
		return err
	})
	return out, err
}

// Download returns a whole document. It is meant for small files such as subtitle archives.
func (p *Pool) Download(ctx context.Context, messageID int, docID, size int64) ([]byte, error) {
	out := make([]byte, 0, size)
	for block := int64(0); block*media.BlockSize < size; block++ {
		data, err := p.FetchBlock(ctx, messageID, docID, block, size)
		if err != nil {
			return nil, err
		}
		out = append(out, data...)
	}
	return out, nil
}

// SendDocument posts a file to the channel and returns the new message id.
func (p *Pool) SendDocument(ctx context.Context, name, caption string, data []byte, replyTo int) (int, error) {
	var id int
	err := p.callDid(ctx, 0, botAPIGap, "send file", name, func(w worker) error {
		var err error
		id, err = w.sendDocument(ctx, name, caption, data, replyTo)
		return err
	})
	return id, err
}

// DeleteMessages removes messages from the channel.
func (p *Pool) DeleteMessages(ctx context.Context, ids []int) error {
	return p.callDid(ctx, 0, botAPIGap, "delete", fmt.Sprintf("%d messages", len(ids)), func(w worker) error {
		return w.deleteMessages(ctx, ids)
	})
}

// ReadyBot returns one connected bot. The caller signs with that bot's id, then sends as that bot.
func (p *Pool) ReadyBot() (int64, error) {
	for _, s := range p.slots {
		if st := s.w.status(); st.Ready {
			return st.ID, nil
		}
	}
	return 0, errors.New("no bot is connected")
}

func (p *Pool) callOn(ctx context.Context, botID int64, fn func(*bot) error) error {
	s, b, err := p.findSlot(botID)
	if err != nil {
		return err
	}
	if !b.status().Ready {
		return fmt.Errorf("bot %d is not connected", botID)
	}
	if err := p.acquireSlot(ctx, s); err != nil {
		return err
	}
	err = fn(b)
	p.finish(s, err, botAPIGap)
	return err
}

// PublishAbout writes the platform key into every connected bot's About text.
func (p *Pool) PublishAbout(ctx context.Context, line string) error {
	var errs []error
	ready := 0
	for _, s := range p.slots {
		b, ok := s.w.(*bot)
		if !ok || !b.status().Ready {
			continue
		}
		ready++
		if err := p.callOn(ctx, b.id, func(b *bot) error { return b.setOwnAbout(ctx, line) }); err != nil {
			errs = append(errs, fmt.Errorf("bot %d: %w", b.id, err))
		}
	}
	if ready == 0 {
		return errors.New("no bot is ready to publish the library key")
	}
	if len(errs) == ready {
		return errors.Join(errs...)
	}
	for _, err := range errs {
		if p.log != nil {
			p.log.Warn("could not publish the library key", "err", err)
		}
	}
	return nil
}

// About reads a bot's About text. hint is a message that bot sent in the library chat.
func (p *Pool) About(ctx context.Context, userID, accessHash int64) (string, error) {
	id, err := p.ReadyBot()
	if err != nil {
		return "", err
	}
	var about string
	err = p.callOn(ctx, id, func(b *bot) error {
		var err error
		about, err = b.about(ctx, userID, accessHash)
		return err
	})
	return about, err
}

// PublicKey reads the library key from a bot's About text. username may include @.
func (p *Pool) PublicKey(ctx context.Context, username string) (ed25519.PublicKey, error) {
	id, err := p.ReadyBot()
	if err != nil {
		return nil, err
	}
	var pub ed25519.PublicKey
	err = p.callOn(ctx, id, func(b *bot) error {
		var err error
		pub, err = b.publicKeyOf(ctx, username)
		return err
	})
	return pub, err
}

// SendText posts a text message, such as a claim card, as one bot.
func (p *Pool) SendText(ctx context.Context, botID int64, text string) (int, error) {
	var id int
	err := p.callOn(ctx, botID, func(b *bot) error {
		var err error
		id, err = b.sendText(ctx, text)
		return err
	})
	p.didID(botID, "send text", text, err)
	return id, err
}

// React sets the reaction people see on a file. It is not the source of truth.
func (p *Pool) React(ctx context.Context, messageID int, emoji string) error {
	id, err := p.ReadyBot()
	if err != nil {
		return err
	}
	return p.callOn(ctx, id, func(b *bot) error { return b.react(ctx, messageID, emoji) })
}

// Repost posts a document that is already in the channel again, with a new caption.
// The document id stays the same. Bot id 0 lets the pool pick the next free bot, so the work is
// shared in turn.
func (p *Pool) Repost(ctx context.Context, botID int64, sourceID int, caption string) (int, error) {
	var id int
	if botID == 0 {
		err := p.callPost(ctx, 0, botAPIGap, "repost", sourceID, func(w worker) error {
			b, ok := w.(*bot)
			if !ok {
				return errors.New("this worker cannot repost")
			}
			var err error
			id, err = b.repostDocument(ctx, sourceID, caption)
			return err
		})
		return id, err
	}
	err := p.callOn(ctx, botID, func(b *bot) error {
		var err error
		id, err = b.repostDocument(ctx, sourceID, caption)
		return err
	})
	p.didPost(botID, "repost", sourceID, err)
	return id, err
}

// EditCaption replaces the caption of a post this bot sent.
func (p *Pool) EditCaption(ctx context.Context, botID int64, messageID int, caption string) error {
	err := p.callOn(ctx, botID, func(b *bot) error { return b.editCaption(ctx, messageID, caption) })
	p.didPost(botID, "edit caption", messageID, err)
	return err
}

// AcceptMirror checks that botID can post in the named channel and is an admin of the main
// channel. It returns the channel's bare id and title.
func (p *Pool) AcceptMirror(ctx context.Context, botID, channelID int64, username string) (int64, string, error) {
	var ch *tg.Channel
	err := p.callOn(ctx, botID, func(b *bot) error {
		var err error
		ch, err = b.openChannel(ctx, channelID, username)
		return err
	})
	if err != nil {
		return 0, "", err
	}
	title := ch.Title
	if title == "" {
		title = fmt.Sprintf("Channel %d", ch.ID)
	}
	return ch.ID, title, nil
}

// CopyMessage forwards one message from the main channel into channelID with that bot.
// The author line is dropped. The returned id is zero when Telegram does not report one.
func (p *Pool) CopyMessage(ctx context.Context, botID int64, messageID int, channelID int64) (int, error) {
	var id int
	err := p.callOn(ctx, botID, func(b *bot) error {
		ch, err := b.openChannel(ctx, channelID, "")
		if err != nil {
			return err
		}
		id, err = b.forwardTo(ctx, messageID, ch, 0)
		return err
	})
	p.didPost(botID, "copy message", messageID, err)
	return id, err
}

// CopyToMirror forwards one message from the main channel into channelID. The next free bot does
// it, so every bot that is an admin of the mirror shares the work. A bot that cannot post there is
// benched for a while and the call goes on with another one. Each bot keeps its own rest and its
// own flood wait. replyTo, when set, is a message already in channelID that this copy answers.
func (p *Pool) CopyToMirror(ctx context.Context, messageID int, channelID int64, replyTo int) (int, error) {
	var id int
	err := p.callPost(ctx, messageID, botAPIGap, "copy message", messageID, p.onMirror(ctx, channelID, func(b *bot, ch *tg.Channel) (err error) {
		id, err = b.forwardTo(ctx, messageID, ch, replyTo)
		return err
	}))
	return id, err
}

// SendDocumentIn posts a file to a mirror channel without a notification.
func (p *Pool) SendDocumentIn(ctx context.Context, channelID int64, name, caption string, data []byte) (int, error) {
	var id int
	err := p.inMirror(ctx, channelID, 0, "send file", name, func(b *bot, ch *tg.Channel) (err error) {
		peer := &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
		id, err = b.sendDocumentTo(ctx, peer, name, caption, data, 0, true)
		return err
	})
	return id, err
}

// DeleteIn removes messages from a mirror channel.
func (p *Pool) DeleteIn(ctx context.Context, channelID int64, ids []int) error {
	return p.inMirror(ctx, channelID, 0, "delete", fmt.Sprintf("%d messages", len(ids)), func(b *bot, ch *tg.Channel) error {
		api, _, err := b.conn()
		if err != nil {
			return err
		}
		_, err = api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{Channel: ch.AsInput(), ID: ids})
		return err
	})
}

// inMirror runs one write in a mirror channel on a bot that may post there.
func (p *Pool) inMirror(ctx context.Context, channelID int64, messageID int, action, detail string, fn func(*bot, *tg.Channel) error) error {
	return p.callDid(ctx, messageID, botAPIGap, action, detail, p.onMirror(ctx, channelID, fn))
}

// MirrorMessages looks up message ids in a mirror channel. A bot that cannot use that channel is
// passed over for it alone, and keeps its other work.
func (p *Pool) MirrorMessages(ctx context.Context, channelID int64, ids []int) ([]media.Message, error) {
	var out []media.Message
	err := p.callAPI(ctx, 0, p.onMirror(ctx, channelID, func(b *bot, _ *tg.Channel) (err error) {
		out, err = b.messagesIn(ctx, channelID, ids)
		return err
	}))
	return out, err
}

// onMirror opens a mirror channel on a bot and runs fn there.
func (p *Pool) onMirror(ctx context.Context, channelID int64, fn func(*bot, *tg.Channel) error) func(worker) error {
	return func(w worker) error {
		b, ok := w.(*bot)
		if !ok {
			return errors.New("this worker cannot write")
		}
		botID := b.status().ID
		if p.isDenied(channelID, botID) {
			return ErrNoMirrorAccess
		}
		ch, err := b.openChannel(ctx, channelID, "")
		if err != nil {
			if errors.Is(err, ErrNoMirrorAccess) || tgerr.Is(err, "CHANNEL_PRIVATE", "CHAT_ADMIN_REQUIRED", "CHANNEL_INVALID", "USER_BANNED_IN_CHANNEL") {
				p.deny(channelID, botID)
				return fmt.Errorf("%w: %v", ErrNoMirrorAccess, err)
			}
			return err
		}
		err = fn(b, ch)
		if err != nil && tgerr.Is(err, "CHANNEL_PRIVATE", "CHANNEL_INVALID", "USER_BANNED_IN_CHANNEL") {
			b.forgetDest(channelID)
			return err
		}
		if err != nil && tgerr.Is(err, "CHAT_ADMIN_REQUIRED", "CHAT_WRITE_FORBIDDEN") {
			b.forgetDest(channelID)
			p.deny(channelID, botID)
			return fmt.Errorf("%w: %v", ErrNoMirrorAccess, err)
		}
		return err
	}
}

const mirrorDenyTime = 10 * time.Minute

func (p *Pool) isDenied(channelID, botID int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	until, ok := p.denied[channelID][botID]
	return ok && time.Now().Before(until)
}

func (p *Pool) deny(channelID, botID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.denied == nil {
		p.denied = map[int64]map[int64]time.Time{}
	}
	if p.denied[channelID] == nil {
		p.denied[channelID] = map[int64]time.Time{}
	}
	p.denied[channelID][botID] = time.Now().Add(mirrorDenyTime)
}

// ForgetMirrorDenials clears the memory of bots that could not post in a channel, for example
// after the bots were made admins there.
func (p *Pool) ForgetMirrorDenials(channelID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.denied, channelID)
}

// BotCheck is what one bot can do in one channel.
type BotCheck struct {
	ID       int64
	Username string
	State    string
	Detail   string
}

// CheckBots asks every bot, one by one, what it can do in a channel right now. Channel 0 is the
// main channel. A bot that cannot connect is listed as offline. Each ready bot is asked on its
// own turn, with its own rest, so a check does not push anyone into a flood wait.
func (p *Pool) CheckBots(ctx context.Context, channelID int64) []BotCheck {
	out := make([]BotCheck, 0, len(p.slots))
	for _, s := range p.slots {
		st := s.w.status()
		c := BotCheck{ID: st.ID, Username: st.Username}
		b, ok := s.w.(*bot)
		if !ok || !st.Ready {
			c.State, c.Detail = CheckOffline, "the bot is not connected"
			if st.Err != nil {
				c.Detail = st.Err.Error()
			}
			out = append(out, c)
			continue
		}
		if err := p.acquireSlot(ctx, s); err != nil {
			c.State, c.Detail = CheckOffline, err.Error()
			out = append(out, c)
			continue
		}
		c.State, c.Detail = b.checkChannel(ctx, channelID)
		p.finish(s, nil, botAPIGap)
		if c.State == CheckOK && channelID != 0 {
			p.undeny(channelID, st.ID)
		}
		out = append(out, c)
	}
	return out
}

func (p *Pool) undeny(channelID, botID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.denied[channelID], botID)
}

func (p *Pool) findBot(id int64) (*bot, error) {
	for _, s := range p.slots {
		b, ok := s.w.(*bot)
		if ok && b.id == id {
			return b, nil
		}
	}
	return nil, errors.New("that bot is not listed")
}

// Warm makes every bot read a little of one file. The first read of a bot has to open a connection
// to the file's data center, which takes seconds, so this keeps that wait away from playback.
func (p *Pool) Warm(ctx context.Context, messageID int, docID int64) {
	var wg sync.WaitGroup
	for _, s := range p.slots {
		if !s.w.status().Ready {
			continue
		}
		wg.Add(1)
		go func(s *slot) {
			defer wg.Done()
			if err := p.acquireSlot(ctx, s); err != nil {
				return
			}
			_, err := s.w.getBlock(ctx, messageID, docID, 0, warmBytes)
			p.finish(s, err, botReadGap)
			if err != nil && p.log != nil {
				p.log.Debug("warm-up read failed", "bot", s.w.status().ID, "err", err)
			}
		}(s)
	}
	wg.Wait()
}

// Thumbnail returns the largest thumbnail of a document.
func (p *Pool) Thumbnail(ctx context.Context, messageID int) ([]byte, error) {
	var out []byte
	err := p.callAPI(ctx, messageID, func(w worker) error {
		var err error
		out, err = w.thumbnail(ctx, messageID)
		return err
	})
	return out, err
}

// callDid runs fn on a bot and records which bot did the work.
func (p *Pool) callDid(ctx context.Context, messageID int, gap time.Duration, action, detail string, fn func(worker) error) error {
	return p.callNoted(ctx, messageID, gap, action, detail, actlog.Post{}, fn)
}

// callPost is callDid for work on one post of the library channel.
func (p *Pool) callPost(ctx context.Context, messageID int, gap time.Duration, action string, post int, fn func(worker) error) error {
	return p.callNoted(ctx, messageID, gap, action, postDetail(post), p.libraryPost(post), fn)
}

func (p *Pool) callNoted(ctx context.Context, messageID int, gap time.Duration, action, detail string, post actlog.Post, fn func(worker) error) error {
	var who worker
	err := p.callGap(ctx, messageID, gap, func(w worker) error {
		who = w
		return fn(w)
	})
	if who != nil {
		p.did(who, action, detail, post, err)
	}
	return err
}

func postDetail(messageID int) string { return fmt.Sprintf("message %d", messageID) }

func (p *Pool) libraryPost(messageID int) actlog.Post {
	return actlog.Post{ChannelID: p.library, MessageID: messageID}
}

func (p *Pool) did(w worker, action, detail string, post actlog.Post, err error) {
	if p == nil || p.journal == nil || w == nil {
		return
	}
	st := w.status()
	p.journal.NotePost("bot", st.ID, st.Username, action, detail, post, err)
}

func (p *Pool) didID(id int64, action, detail string, err error) {
	p.noteID(id, action, detail, actlog.Post{}, err)
}

// didPost records what a bot did with one post of the library channel.
func (p *Pool) didPost(id int64, action string, messageID int, err error) {
	p.noteID(id, action, postDetail(messageID), p.libraryPost(messageID), err)
}

func (p *Pool) noteID(id int64, action, detail string, post actlog.Post, err error) {
	if p == nil || p.journal == nil || id == 0 {
		return
	}
	name := ""
	if b, findErr := p.findBot(id); findErr == nil {
		name = b.status().Username
	}
	p.journal.NotePost("bot", id, name, action, detail, post, err)
}

// call runs fn on a free bot and retries on another bot when Telegram refuses.
// Flood waits do not count as attempts, so ctx must carry a deadline.
func (p *Pool) call(ctx context.Context, messageID int, fn func(worker) error) error {
	return p.callGap(ctx, messageID, botReadGap, fn)
}

// callAPI is call with the slower rest used for channel methods.
func (p *Pool) callAPI(ctx context.Context, messageID int, fn func(worker) error) error {
	return p.callGap(ctx, messageID, botAPIGap, fn)
}

func (p *Pool) callGap(ctx context.Context, messageID int, gap time.Duration, fn func(worker) error) error {
	var lastErr error
	skipped := 0
	for attempt := 0; attempt < maxAttempts; {
		s, err := p.acquire(ctx, gap == botReadGap)
		if err != nil {
			if lastErr != nil {
				return fmt.Errorf("%w (last error: %v)", err, lastErr)
			}
			return err
		}
		err = fn(s.w)
		p.finish(s, err, gap)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrMessageGone) {
			return err
		}
		lastErr = err

		if _, ok := tgerr.AsFloodWait(err); ok {
			continue
		}
		attempt++
		switch {
		case tgerr.Is(err, "FILE_REFERENCE_EXPIRED", "FILE_REFERENCE_INVALID", "FILE_ID_INVALID"):
			s.w.invalidate(messageID)
		case tgerr.Is(err, "CHANNEL_PRIVATE", "CHANNEL_INVALID", "CHAT_ADMIN_REQUIRED", "AUTH_KEY_UNREGISTERED", "USER_DEACTIVATED"):
			p.bench(s, accessBenchTime, false)
			p.log.Warn("bot lost access and is benched", "bot", s.w.status().ID, "err", err)
		case errors.Is(err, ErrNoMirrorAccess):
			// Only that other channel is closed to this bot. Reading and playback go on, and the
			// next bot in turn gets the call at once.
			if skipped < 2*len(p.slots) {
				skipped++
				attempt--
			}
		default:
			select {
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return fmt.Errorf("gave up after %d attempts: %w", maxAttempts, lastErr)
}

func (p *Pool) acquire(ctx context.Context, read bool) (*slot, error) {
	user := tguser.UserJob(ctx)
	for {
		if s := p.tryAcquire(time.Now(), user, read); s != nil {
			return s, nil
		}
		select {
		case <-time.After(acquirePollDelay):
		case <-ctx.Done():
			return nil, fmt.Errorf("no bot available: %w", ctx.Err())
		}
	}
}

// tryAcquire picks the ready bot with the fewest running calls, rotating between ties.
func (p *Pool) tryAcquire(now time.Time, user, read bool) *slot {
	// Work that is not a read and that nobody asked for leaves the playback bots alone while something plays.
	hold := !user && !read && p.playing != nil && p.playing()
	p.mu.Lock()
	defer p.mu.Unlock()
	var kept map[*slot]bool
	if hold {
		kept = p.playbackSlots()
	}
	var best *slot
	bestIndex := 0
	for i := range p.slots {
		idx := (p.next + i) % len(p.slots)
		s := p.slots[idx]
		if kept[s] || slotBusy(s, now, p.concurrency, user) {
			continue
		}
		if best == nil || s.inflight < best.inflight {
			best, bestIndex = s, idx
		}
	}
	if best == nil {
		return nil
	}
	best.inflight++
	p.next = (bestIndex + 1) % len(p.slots)
	return best
}

// playbackSlots are the bots kept for playback while something plays: the first few that are ready,
// but never all of them, so a pool of two still has a bot for everything else. The caller holds the lock.
func (p *Pool) playbackSlots() map[*slot]bool {
	var ready []*slot
	for _, s := range p.slots {
		if s.w.status().Ready {
			ready = append(ready, s)
		}
	}
	n := min(PlaybackBots, len(ready)-1)
	kept := map[*slot]bool{}
	for _, s := range ready[:max(n, 0)] {
		kept[s] = true
	}
	return kept
}

// SetPlaying tells the pool how to see that something is playing. While it returns true,
// PlaybackBots bots only read for playback. Nil turns the reservation off.
func (p *Pool) SetPlaying(f func() bool) {
	p.mu.Lock()
	p.playing = f
	p.mu.Unlock()
}

func (p *Pool) findSlot(id int64) (*slot, *bot, error) {
	for _, s := range p.slots {
		b, ok := s.w.(*bot)
		if ok && b.id == id {
			return s, b, nil
		}
	}
	return nil, nil, errors.New("that bot is not listed")
}

func (p *Pool) acquireSlot(ctx context.Context, s *slot) error {
	user := tguser.UserJob(ctx)
	for {
		if p.tryTake(s, time.Now(), user) {
			return nil
		}
		select {
		case <-time.After(acquirePollDelay):
		case <-ctx.Done():
			return fmt.Errorf("bot is busy: %w", ctx.Err())
		}
	}
}

func (p *Pool) tryTake(s *slot, now time.Time, user bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slotBusy(s, now, p.concurrency, user) {
		return false
	}
	s.inflight++
	return true
}

func slotBusy(s *slot, now time.Time, limit int, user bool) bool {
	if s.inflight >= limit || now.Before(s.floodUntil) || now.Before(s.benchUntil) || !s.w.status().Ready {
		return true
	}
	// A job the person asked for skips the voluntary rest. A flood wait still applies.
	return !user && now.Before(s.gapUntil)
}

// finish returns the bot to the queue. A success starts the rest. A flood wait benches it.
func (p *Pool) finish(s *slot, err error, gap time.Duration) {
	p.release(s, err, gap)
	if d, ok := tgerr.AsFloodWait(err); ok {
		p.bench(s, d+floodMargin, true)
		if p.log != nil {
			p.log.Warn("bot hit a flood wait", "bot", s.w.status().ID, "wait", d)
		}
	}
}

func (p *Pool) release(s *slot, err error, gap time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.inflight > 0 {
		s.inflight--
	}
	s.lastUnix = time.Now().Unix()
	ok := err == nil
	if !ok {
		if _, flood := tgerr.AsFloodWait(err); !flood {
			s.failures++
		}
	}
	if ok {
		if gap == botReadGap || gap == sparseGap {
			s.reads++
		} else {
			s.writes++
		}
		s.calls++
		if gap > 0 {
			s.gapUntil = time.Now().Add(gap)
		}
	}
}

func (p *Pool) bench(s *slot, d time.Duration, flood bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	until := time.Now().Add(d)
	if flood {
		s.floods++
		s.floodUntil = until
		return
	}
	s.benchUntil = until
}
