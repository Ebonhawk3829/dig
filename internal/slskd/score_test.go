package slskd

import "testing"

var defaultWeights = ScoreWeights{Completeness: 0.45, Dirname: 0.25, Format: 0.20, Source: 0.10}

func halestormCandidate() Candidate {
	files := make([]File, 11)
	for i := range files {
		files[i] = File{Filename: `Music\Halestorm\Halestorm\track.flac`, Size: 30_000_000}
	}
	return Candidate{
		Username: "peer", ParentDir: `Music\Halestorm\Halestorm`,
		Files: files, HasFreeSlot: true, UploadSpeed: 12_800_000,
	}
}

// With no MusicBrainz track count, completeness used to score as 0, capping
// every candidate at 55% and rejecting all of them (seen live: 656/656
// Halestorm folders rejected, the best a complete FLAC set at 48%).
func TestScoreUnknownTrackCountDoesNotRejectEverything(t *testing.T) {
	got := ScoreCandidates([]Candidate{halestormCandidate()}, "Halestorm", "Halestorm", 0, defaultWeights, 0.70, 0.50)
	if got[0].Band == "reject" {
		t.Fatalf("complete FLAC set rejected with unknown track count: score=%.2f", got[0].Score)
	}
	if got[0].Score > 1.0 {
		t.Fatalf("score above 1: %.2f", got[0].Score)
	}
}

func TestScoreKnownTrackCountStillUsesCompleteness(t *testing.T) {
	full := ScoreCandidates([]Candidate{halestormCandidate()}, "Halestorm", "Halestorm", 11, defaultWeights, 0.70, 0.50)
	half := ScoreCandidates([]Candidate{halestormCandidate()}, "Halestorm", "Halestorm", 22, defaultWeights, 0.70, 0.50)
	if !(full[0].Score > half[0].Score) {
		t.Fatalf("completeness ignored: full=%.2f half=%.2f", full[0].Score, half[0].Score)
	}
}
