package main

import (
	"strings"
	"testing"
)

func TestPaneArgsDropPane(t *testing.T) {
	got := strings.Join(paneArgs([]string{"--tiered", "--pane", "-pane=true", "--title", "Which?", "--", "--pane"}), " ")
	if got != "--tiered --title Which?" {
		t.Fatalf("got %q", got)
	}
}
