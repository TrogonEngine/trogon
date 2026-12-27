package photo

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// maxName bounds the game's name in bytes, so that the whole name stays far
// below what file systems allow.
const maxName = 80

// safeName makes a file or folder name that every system takes from any
// text.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, s)
	for len(s) > maxName {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	// Windows drops dots and spaces at the end, and a dot at the start hides
	// the file elsewhere.
	if s = strings.Trim(s, ". "); s == "" {
		return "Screenshot"
	}
	// Windows keeps these for devices, whatever the extension.
	base, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch base = strings.TrimSpace(base); base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return "_" + s
	}
	if n := strings.TrimLeft(base, "COMLPT"); len(base) >= 4 && (base[:3] == "COM" || base[:3] == "LPT") &&
		utf8.RuneCountInString(n) == 1 && strings.Contains("0123456789¹²³", n) {
		return "_" + s
	}
	return s
}

// writePicture saves img in dir under the name of the game and the time. It
// never replaces a file, and leaves none behind when it fails.
func writePicture(dir, game string, at time.Time, img image.Image) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(dir, safeName(game)+at.Format(" 2006-01-02 15.04.05"))
	name := base + ".png"
	for n := 2; ; n++ {
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) && n < 1000 {
			name = fmt.Sprintf("%s (%d).png", base, n)
			continue
		}
		if err != nil {
			return "", err
		}
		if capture, ok := img.(interface{ EncodePNG(io.Writer) error }); ok {
			err = capture.EncodePNG(f)
		} else {
			err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
		}
		err = errors.Join(err, f.Close())
		if err != nil {
			return "", errors.Join(err, os.Remove(name))
		}
		return name, nil
	}
}
