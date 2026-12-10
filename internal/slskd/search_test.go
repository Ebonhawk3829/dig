package slskd

import (
	"strings"
	"testing"
)

// The composed ladder must never carry a bare "-" token, and must include
// album-wildcarded rungs: "Memento Mori" is on Soulseek's excluded-phrase
// list, so only "Flyleaf *emento *ori" finds Flyleaf's album.
func TestBuildAlbumQueryLadder(t *testing.T) {
	ladder := BuildAlbumQueryLadder("Flyleaf", "Memento Mori", 2009)
	if len(ladder) == 0 {
		t.Fatal("empty ladder")
	}
	want := []string{
		"Flyleaf Memento Mori 2009",
		"*lyleaf Memento Mori 2009",
		"Flyleaf Memento Mori",
		"*lyleaf Memento Mori",
		"Flyleaf *emento *ori",
		"*lyleaf *emento *ori",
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
	if got, want := ladder[0], "Nada Surf Let Go Deluxe"; got != want {
		t.Errorf("exact rung = %q, want %q", got, want)
	}
}

func TestBuildAlbumQueryLadderShortAlbumWordsDedupe(t *testing.T) {
	// Words under 3 chars aren't wildcarded, so an all-short title yields no
	// distinct album-wildcard rungs; dedupe must drop the repeats.
	got := BuildAlbumQueryLadder("Weezer", "Ok", 0)
	want := []string{"Weezer Ok", "*eezer Ok", "Weezer", "*eezer"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ladder = %q, want %q", got, want)
	}
}
