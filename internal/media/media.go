// Package media holds the types shared across the service.
package media

import (
	"errors"
	"fmt"
	"time"
)

// ErrDownload marks a file whose bytes Telegram did not give, as opposed to a failure to find
// its message.
var ErrDownload = errors.New("cannot download the file")

// BlockSize is the unit of every Telegram read and of the disk cache.
const BlockSize int64 = 1 << 20

// File is one video document in the channel, addressed by its message id.
//
// A file that is not in Telegram has a Backend and a Key instead. Its MessageID is only a number in
// its own catalog, its ChannelID is zero, and its DocID is negative and changes with the content.
type File struct {
	MessageID int
	ChannelID int64
	DocID     int64
	Size      int64
	// Backend names where the file is kept, and Key names it there. Both are empty for Telegram.
	Backend string
	Key     string
	// Width and Height are the picture size in pixels. Telegram sends them for a video,
	// and a header read fills them when the name does not say. Zero means unknown.
	Width    int
	Height   int
	MIME     string
	FileName string
	Caption  string
	Date     time.Time
	HasThumb bool
	// Kept is a file a person sent to a bot by hand. No size or country choice removes it.
	Kept bool

	// RelPath is the .strm location inside the library, using forward slashes.
	RelPath string
	// ProbedAt is zero until Jellyfin has probed this file.
	ProbedAt time.Time
	// DurationSeconds is what Telegram says about a video, until a probe has measured it. Zero
	// means unknown, as for a video sent as a plain file.
	DurationSeconds int
	// SubtitleOutcome is empty until the subtitle check has finished.
	SubtitleOutcome string
	// ExtractState is empty until the embedded subtitles have been handled.
	ExtractState string
	// FromID is the account that posted the message. In a channel it is often empty.
	FromID int64
	// AccessHash finds FromID with users.getFullUser. Zero when the message did not bring one.
	AccessHash int64
	// ReplyTo is the message this one replies to, or zero.
	ReplyTo int
	// Edited is when the caption was last edited, or zero for a message that never was.
	Edited time.Time
}

// Ref names the file for good. Watch progress hangs on it, so it must never change for a file that
// stays where it is.
func (f File) Ref() string {
	if f.Backend == "" {
		return fmt.Sprintf("%d/%d", f.ChannelID, f.MessageID)
	}
	return f.Backend + ":" + f.Key
}

// Values of File.ExtractState.
const (
	ExtractNone = "none" // the file has no embedded subtitles to keep
	ExtractDone = "done" // the subtitles are in the channel and in Jellyfin's cache
)

// Attachment is a subtitle file or archive in the channel.
type Attachment struct {
	MessageID int
	DocID     int64
	Size      int64
	FileName  string
	// ReplyTo is the message this one replies to, or zero.
	ReplyTo int
}

// Message is the result of looking up one id in the channel.
type Message struct {
	ID int
	// Exists is false when the id was never used or the message was deleted.
	Exists bool
	// Text is the caption, or the whole body when the message has no file.
	Text string
	// FromID is the account that posted the message.
	FromID int64
	// AccessHash finds FromID with users.getFullUser. Zero when the message did not bring one.
	AccessHash int64
	// Date is Telegram's date for the message.
	Date time.Time
	// Edited is when the message was last edited, or zero.
	Edited time.Time
	// ReplyTo is the message this one replies to, or zero.
	ReplyTo int
	// File is nil when the message exists but holds no video.
	File *File
	// Attachment is set when the message holds a subtitle file.
	Attachment *Attachment
	// Document is set when the message holds any file with a name.
	Document *Document
}

// Document names a file in a message, whatever it holds.
type Document struct {
	ID   int64
	Size int64
	Name string
}
