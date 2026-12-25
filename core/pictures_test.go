package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPicturesFolder(t *testing.T) {
	line := func(v string) string { return "# comment\nXDG_MUSIC_DIR=\"$HOME/Music\"\nXDG_PICTURES_DIR=" + v + "\n" }
	for _, c := range []struct{ goos, file, config, want string }{
		{"linux", "", "", "/home/p/Pictures"},
		{"linux", line(`"$HOME/Imagens de férias"`), "", "/home/p/Imagens de férias"},
		{"linux", line(`"/data/pic\"s"`), "/conf", `/data/pic"s`},
		{"linux", line(`"$HOME/"`), "", "/home/p/Pictures"},
		{"linux", line(`"relative"`), "relative", "/home/p/Pictures"},
		{"darwin", "", "", filepath.Join("/home/p", "Pictures")},
		{"windows", "", "", filepath.Join("/home/p", "Pictures")},
	} {
		at := "/home/p/.config/user-dirs.dirs"
		if c.config == "/conf" {
			at = "/conf/user-dirs.dirs"
		}
		got, err := resolvePictures(c.goos, "/home/p", func(string) string { return c.config }, func(name string) ([]byte, error) {
			if c.file == "" || name != at {
				return nil, os.ErrNotExist
			}
			return []byte(c.file), nil
		})
		if err != nil || got != c.want {
			t.Errorf("%+v: got %q, %v", c, got, err)
		}
	}
	if _, err := resolvePictures("js", "/", nil, nil); err == nil {
		t.Error("no error for a browser")
	}
}
