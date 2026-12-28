package indexer

import (
	"context"
	"fmt"
	"strings"
)

// Delete removes a file a person no longer wants: its post in the channel, the posts it was made
// from, the subtitle files Kino posted under it, and its place in the library. The posts go first,
// because a file that only left the library would come back with the next reading of the channel.
func (x *Indexer) Delete(ctx context.Context, messageID int) error {
	f, err := x.cat.Get(ctx, messageID)
	if err != nil {
		return err
	}
	all, err := x.cat.Attachments(ctx)
	if err != nil {
		return err
	}
	var own []int
	for _, a := range all {
		if a.ReplyTo == messageID && (strings.HasPrefix(a.FileName, ArchivePrefix) || isShared(a.FileName)) {
			own = append(own, a.MessageID)
		}
	}
	copies, err := x.cat.CopiesOfPost(ctx, messageID, f.DocID)
	if err != nil {
		return err
	}
	ids := append(append([]int{messageID}, own...), copies...)
	dctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := x.src.DeleteMessages(dctx, ids); err != nil {
		return fmt.Errorf("delete from the channel: %w", err)
	}
	if err := x.remove(ctx, f); err != nil {
		return err
	}
	if err := x.cat.ForgetPublished(ctx, messageID, f.DocID); err != nil {
		return err
	}
	for _, id := range own {
		if err := x.cat.DeleteAttachment(ctx, id); err != nil {
			return err
		}
	}
	x.log.Info("file deleted by hand", "message", messageID, "path", f.RelPath)
	return nil
}
