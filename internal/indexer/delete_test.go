package indexer

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
)

// refusing is a channel that does not let a post be deleted.
type refusing struct{ *fakeSource }

func (refusing) DeleteMessages(context.Context, []int) error { return errors.New("not allowed") }

func twoCopies(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.src.video(1, "Film.2020.1080p.mkv", "")
	r.src.video(2, "Film.2020.720p.mkv", "")
	if _, err := r.idx.Sync(t.Context(), FullWindow); err != nil {
		t.Fatal(err)
	}
	for _, a := range []media.Attachment{
		{MessageID: 3, FileName: ArchivePrefix + "one.zip", ReplyTo: 1},
		{MessageID: 4, FileName: "somebody.srt", ReplyTo: 1},
		{MessageID: 5, FileName: ArchivePrefix + "two.zip", ReplyTo: 2},
	} {
		if err := r.cat.PutAttachment(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *rig) files(t *testing.T) (ids []int) {
	t.Helper()
	all, err := r.cat.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		ids = append(ids, f.MessageID)
	}
	return ids
}

func TestDeleteRemovesThePostAndItsArchive(t *testing.T) {
	r := twoCopies(t)
	if err := r.idx.Delete(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	// The subtitle a person sent is not Kino's to delete.
	if !slices.Equal(r.src.deleted, []int{1, 3}) {
		t.Errorf("deleted from the channel = %v", r.src.deleted)
	}
	if left := r.files(t); !slices.Equal(left, []int{2}) {
		t.Errorf("left = %v", left)
	}
	if _, err := r.idx.Sync(t.Context(), FullWindow); err != nil {
		t.Fatal(err)
	}
	if left := r.files(t); !slices.Equal(left, []int{2}) {
		t.Errorf("after a scan = %v", left)
	}
}

func TestDeleteKeepsTheFileWhenTheChannelRefuses(t *testing.T) {
	r := twoCopies(t)
	r.idx.src = refusing{r.src}
	if err := r.idx.Delete(t.Context(), 1); err == nil {
		t.Fatal("no error")
	}
	if left := r.files(t); !slices.Equal(left, []int{1, 2}) {
		t.Errorf("left = %v", left)
	}
}

func TestDeleteRemovesThePostAFileWasMadeFrom(t *testing.T) {
	r := twoCopies(t)
	// Message 10 is what somebody sent, and 1 was made from it. 11 is the same video sent again.
	for id, state := range map[int]string{10: "ready", 11: "duplicate"} {
		ready := 0
		if state == "ready" {
			ready = 1
		}
		if err := r.cat.SetInbox(t.Context(), id, state, ready, 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.idx.Delete(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.src.deleted, []int{1, 3, 10, 11}) {
		t.Errorf("deleted from the channel = %v", r.src.deleted)
	}
	if known, err := r.cat.DocPublished(t.Context(), 100); err != nil || known {
		t.Errorf("the video still counts as published: %v, %v", known, err)
	}
	if _, err := r.idx.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := r.files(t); !slices.Equal(left, []int{2}) {
		t.Errorf("left = %v", left)
	}
}
