package jfapi

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestCopiesOfATitle(t *testing.T) {
	r := newRig(t)
	films, err := r.server.Copies(t.Context(), false, 603)
	if err != nil {
		t.Fatal(err)
	}
	if len(films) != 2 || films[0].File.MessageID != matrix4K || films[1].File.MessageID != matrixHD || films[0].Seconds != 1000 {
		t.Fatalf("copies = %+v", films)
	}
	if !slices.Equal(films[0].Beside, []string{"eng"}) || len(films[1].Beside) != 0 {
		t.Errorf("subtitles beside = %v and %v", films[0].Beside, films[1].Beside)
	}

	if shows, err := r.server.Copies(t.Context(), true, 603); err != nil || len(shows) != 0 {
		t.Errorf("a film was listed as a series: %v, %v", shows, err)
	}

	f, err := r.server.CopyFile(t.Context(), films[1].ID)
	if err != nil || f.MessageID != matrixHD {
		t.Fatalf("file = %+v, %v", f, err)
	}
	if _, err := r.server.CopyFile(t.Context(), r.id(matrixHD)); !errors.Is(err, ErrNoCopy) {
		t.Errorf("the id of a film named a file: %v", err)
	}
}

func TestForgetDropsARemovedCopyAtOnce(t *testing.T) {
	r := newRig(t)
	films, err := r.server.Copies(t.Context(), false, 603)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.server.opts.Files[0].(interface {
		Delete(ctx context.Context, messageID int) error
	}).Delete(t.Context(), matrix4K); err != nil {
		t.Fatal(err)
	}
	r.server.Forget()
	if _, err := r.server.CopyFile(t.Context(), films[0].ID); !errors.Is(err, ErrNoCopy) {
		t.Errorf("the removed copy is still there: %v", err)
	}
	if left, err := r.server.Copies(t.Context(), false, 603); err != nil || len(left) != 1 || left[0].File.MessageID != matrixHD {
		t.Errorf("left = %+v, %v", left, err)
	}
}
