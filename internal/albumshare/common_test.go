package albumshare

import "testing"

func TestAlbumDir(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  string
	}{
		{"one track", []string{"Artist/1988 Album/10-Song.flac"}, "Artist/1988 Album"},
		{"tracks", []string{"Artist/1988 Album/01-A.flac", "Artist/1988 Album/02-B.flac"}, "Artist/1988 Album"},
		{"discs", []string{"Artist/Album/CD1/01-A.flac", "Artist/Album/CD2/01-A.flac"}, "Artist/Album"},
		{"a file at the root", []string{"Song.flac"}, ""},
		{"none", nil, ""},
	}
	for _, c := range cases {
		if got := AlbumDir(c.files); got != c.want {
			t.Errorf("%s: AlbumDir(%q) = %q, want %q", c.name, c.files, got, c.want)
		}
	}
}

func TestRelativeToRoot(t *testing.T) {
	roots := []string{"/mnt/music/flac", "/mnt/music"}
	if got, ok := relativeToRoot("/mnt/music/flac/A/B/1.flac", roots); !ok || got != "A/B/1.flac" {
		t.Errorf("deepest root: got %q %v", got, ok)
	}
	if _, ok := relativeToRoot("/mnt/musicx/A/1.flac", roots); ok {
		t.Errorf("a sibling folder with a longer name is not under the root")
	}
}
