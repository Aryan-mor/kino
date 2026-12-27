package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/chanindex"
)

func TestWhichAnnouncedChannelsAreOpened(t *testing.T) {
	items := []chanindex.Announced{
		{Ref: "@films", Tags: []string{"direct-file"}},
		{Ref: "@films", Tags: []string{"direct-file"}},
		{Ref: "@paper", Tags: []string{"news"}},
		{Ref: "@Listed", Tags: []string{"direct-file"}},
		{Ref: "@mymirror", Tags: []string{"direct-file"}},
		{Ref: "c/99", Tags: []string{"news", "direct-file"}},
	}
	listed := []catalog.Source{{Username: "listed"}}
	mine := func(name string) bool { return strings.EqualFold(name, "MyMirror") }
	if got := fmt.Sprint(announcedFor(items, "direct-file", listed, mine)); got != "[@films c/99]" {
		t.Fatalf("got %s", got)
	}
}
