package slskd

import "testing"

func TestLiveRecordingsAreRejected(t *testing.T) {
	for _, c := range []struct {
		artist, album, dir string
		reject             bool
	}{
		{"Hole", "Live Through This", `Music\Hole\Live Through This`, false},
		{"Hole", "Live Through This", `Music\Hole\Live Through This (Live)`, true},
		{"Live", "Throwing Copper", `Music\Live\Throwing Copper`, false},
		{"Live", "Throwing Copper", `Music\Live - Throwing Copper (1994)`, false},
		{"Live", "Throwing Copper", `Music\Live - 1994 - Throwing Copper`, false},
		{"Toto", "Toto IV", `Live\Studio Albums\Toto\Toto IV`, false},
		{"Toto", "Toto IV", `Music\Toto\Toto IV (Live)`, true},
		{"Toto", "Toto IV", `Music\Toto\Toto IV [Live in Tokyo, 1982]`, true},
		{"Toto", "Toto IV", `Music\Toto\Toto-Toto_IV-live-1999`, true},
		{"Toto", "Toto IV", `Music\Toto\Live at Montreux`, true},
		{"Toto", "Toto IV", `Music\Toto\Toto_-_Live_1999`, true},
		{"Toto", "Toto IV", `Music\Toto\Toto IV Live`, true},
		{"Toto", "Toto IV", `Music\Toto\Olive Deliver (Alive)`, false},
		{"The Who", "Live at Leeds", `Music\The Who\Live at Leeds`, false}, // asked for
	} {
		got := ScoreCandidates([]Candidate{{ParentDir: c.dir}}, c.artist, c.album, 1, defaultWeights, .7, .5)[0]
		if (got.RejectReason != "") != c.reject {
			t.Errorf("%s: %q", c.dir, got.RejectReason)
		}
	}
}

func TestOnlyDiscFoldersJoinTheirAlbum(t *testing.T) {
	for name, disc := range map[string]bool{
		"CD1": true, "Disc 2": true, "disc_03": true, "Disk-1": true, "CD 1 of 2": true, "Disc One": true, "CD II": true, "cd": true,
		"Disco": false, "Discord": false, "Discovery": false, "cds": false, "CDM": false, "Disc 100": false,
	} {
		want := `Music\Artist\` + name
		if disc {
			want = `Music\Artist`
		}
		if got := AlbumDir(`Music\Artist\` + name + `\1.flac`); got != want {
			t.Errorf("%s: album folder %s", name, got)
		}
	}
}
