package tguser

import (
	"context"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/Aryan-mor/kino/internal/sign"
)

func TestRefusedFilesDoNotCountAsInTheLibrary(t *testing.T) {
	m := &Manager{TurnedDown: func(_ context.Context, id int) bool { return id == 2 }}
	got := m.inLibrary(context.Background(), []tg.MessageClass{
		&tg.Message{ID: 1, Message: sign.WithHeader(sign.StatusRejected, "unidentified", "", "#tm_m_603")},
		&tg.Message{ID: 2, Message: "#tm_m_603"}, // skipped for its size, so no status line
		&tg.Message{ID: 3, Message: "#tm_m_603"},
	})
	if got.n != 1 || len(got.texts) != 1 {
		t.Fatalf("%+v", got)
	}
}
