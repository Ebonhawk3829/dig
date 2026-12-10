package slskd

import (
	"strings"
	"testing"
)

// Soulseek/slskd treats a '-' token as an exclusion, so any query containing a
// space-surrounded hyphen matches nothing. Regression test for the album
// ladder building "artist - album" style queries.
func TestBuildAlbumQueryLadderHasNoHyphenTokens(t *testing.T) {
	ladder := BuildAlbumQueryLadder("Flyleaf", "Memento Mori", 2009)
	if len(ladder) == 0 {
		t.Fatal("empty ladder")
	}
	want := []string{
		"Flyleaf Memento Mori 2009",
		"*lyleaf Memento Mori 2009",
		"Flyleaf Memento Mori",
		"*lyleaf Memento Mori",
		"Flyleaf",
		"*lyleaf",
	}
	if len(ladder) != len(want) {
		t.Fatalf("ladder length = %d, want %d: %q", len(ladder), len(want), ladder)
	}
	for i, q := range ladder {
		if q != want[i] {
			t.Errorf("rung %d = %q, want %q", i, q, want[i])
		}
		for _, f := range strings.Fields(q) {
			if f == "-" {
				t.Errorf("rung %d (%q) contains a bare '-' exclusion token", i, q)
			}
		}
	}
}

func TestBuildAlbumQueryLadderSanitisesInputs(t *testing.T) {
	// artist/album strings that themselves carry " - " must not leak it into
	// the composed query either.
	ladder := BuildAlbumQueryLadder("Nada Surf - ", "Let Go (Deluxe)", 0)
	for i, q := range ladder {
		if strings.Contains(q, " - ") || strings.Contains(q, "(") || strings.Contains(q, ")") {
			t.Errorf("rung %d = %q: hyphen/paren survived sanitising", i, q)
		}
	}
	if got, want := ladder[len(ladder)-4], "Nada Surf Let Go Deluxe"; got != want {
		t.Errorf("exact rung = %q, want %q", got, want)
	}
}
