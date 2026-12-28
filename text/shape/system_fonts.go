package shape

import (
	"os"
	"path/filepath"
	"runtime"
)

// WarmSystemFonts discovers and parses the process-wide CJK and emoji
// fallbacks. Call it from a startup task to move that work off the UI thread.
// A layout that needs a fallback before discovery finishes waits for it.
func WarmSystemFonts() {
	systemCJK()
	sharedEmoji()
}

// desktopFonts lists common native font files for systems that usually have
// no fontconfig. As with fc-list, the caller checks the actual glyphs.
func desktopFonts(goos, windir, home string) (cjk, emoji []string) {
	var system, user string
	var names []string
	switch goos {
	case "windows":
		if windir != "" {
			system = filepath.Join(windir, "Fonts")
		}
		if home != "" {
			user = filepath.Join(home, "AppData", "Local", "Microsoft", "Windows", "Fonts")
		}
		names = []string{"YuGothR.ttc", "msyh.ttc", "meiryo.ttc", "msjh.ttc", "malgun.ttf"}
	case "darwin":
		system = "/System/Library/Fonts"
		if home != "" {
			user = filepath.Join(home, "Library", "Fonts")
		}
		names = []string{"ヒラギノ角ゴシック W3.ttc", "PingFang.ttc", "AppleSDGothicNeo.ttc", "Supplemental/Songti.ttc"}
	default:
		return nil, nil
	}
	for _, dir := range []string{system, user} {
		if dir == "" {
			continue
		}
		for _, name := range names {
			cjk = append(cjk, filepath.Join(dir, name))
		}
		emoji = append(emoji, filepath.Join(dir, "NotoEmoji-Regular.ttf"), filepath.Join(dir, "NotoEmoji-VariableFont_wght.ttf"))
		if goos == "windows" {
			emoji = append(emoji, filepath.Join(dir, "seguiemj.ttf"))
		}
	}
	return cjk, emoji
}

func nativeFonts() (cjk, emoji []string) {
	home, _ := os.UserHomeDir()
	return desktopFonts(runtime.GOOS, os.Getenv("WINDIR"), home)
}
