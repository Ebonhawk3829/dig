package slskd

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// Candidate is one grouped folder of files from a single peer — a potential
// download of the album.
type Candidate struct {
	Username     string
	ParentDir    string // remote album directory (disc-level dirs collapsed)
	Files        []File
	Extras       []File // cover art, cue sheets, logs: downloaded, never scored
	HasFreeSlot  bool
	UploadSpeed  int64
	QueueLength  int
}

// AudioExts are extensions dig treats as audio files.
var AudioExts = map[string]bool{
	"flac": true, "mp3": true, "ogg": true, "opus": true, "m4a": true,
	"aac": true, "wav": true, "ape": true, "wv": true, "alac": true,
	"aiff": true, "aif": true, "wma": true,
}

// LosslessExts are extensions dig treats as lossless.
var LosslessExts = map[string]bool{
	"flac": true, "wav": true, "ape": true, "wv": true, "alac": true,
	"aiff": true, "aif": true,
}

// GroupResponses flattens peer responses into candidates keyed by
// (username, parent_directory), walking up past Disc N / CD N directories so
// multi-disc albums group at the album level.
func GroupResponses(responses []UserResponse) []Candidate {
	type key struct{ user, dir string }
	groups := make(map[key]*Candidate)
	extras := make(map[key][]File)

	for _, r := range responses {
		for _, f := range r.Files {
			dir := AlbumDir(f.Filename)
			k := key{r.Username, dir}
			if !AudioExts[ExtensionFromFilename(f.Filename)] {
				extras[k] = append(extras[k], f)
				continue
			}
			c, ok := groups[k]
			if !ok {
				c = &Candidate{
					Username:    r.Username,
					ParentDir:   dir,
					HasFreeSlot: r.HasFreeUploadSlot,
					UploadSpeed: r.UploadSpeed,
					QueueLength: r.QueueLength,
				}
				groups[k] = c
			}
			c.Files = append(c.Files, f)
		}
	}

	out := make([]Candidate, 0, len(groups))
	for k, c := range groups {
		c.Extras = extras[k]
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Username != out[j].Username {
			return out[i].Username < out[j].Username
		}
		return out[i].ParentDir < out[j].ParentDir
	})
	return out
}

// ExtensionFromFilename returns the lowercase extension, falling back to
// parsing the filename because slskd's extension field is unreliable.
func ExtensionFromFilename(filename string) string {
	name := filename
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '.'); i < 0 {
		return ""
	}
	return strings.ToLower(name[strings.LastIndexByte(name, '.')+1:])
}

// AlbumDir extracts the album-level directory from a Soulseek path, walking
// up past "Disc N" / "CD N" components. Soulseek paths use backslashes.
func AlbumDir(filename string) string {
	// normalise separators
	p := strings.ReplaceAll(filename, "\\", "/")
	dir := path.Dir(p)
	parts := strings.Split(dir, "/")

	for len(parts) > 1 {
		last := strings.ToLower(parts[len(parts)-1])
		if isDiscDir(last) {
			parts = parts[:len(parts)-1]
			continue
		}
		break
	}
	return strings.Join(parts, "\\")
}

// discDir matches a whole folder name that only says which disc it is, so
// "CD1" and "Disc 2" are joined to their album but Disco and Discovery stay
// albums of their own.
var discDir = regexp.MustCompile(`^(?:disc|disk|cd)(?:[\s._#-]*\d{1,2}(?:\s*of\s*\d{1,2})?|[\s._-]+(?:[a-d]|[ivx]+|one|two|three|four|five|six|seven|eight|nine|ten))?$`)

func isDiscDir(name string) bool {
	return discDir.MatchString(strings.ToLower(strings.TrimSpace(name)))
}
