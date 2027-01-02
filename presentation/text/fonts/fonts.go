// Package fonts embeds the faces used by the shape package.
// Inter matches the gogpu/ui default face, so Latin
// text in a shaped line looks like the rest of the UI. The Noto Sans Arabic,
// Hebrew and Devanagari faces support variable weights. See OFL.txt
// and README.md for licenses and provenance.
package fonts

import _ "embed"

var (
	//go:embed Inter-Regular.ttf
	InterRegular []byte
	//go:embed Inter-Bold.ttf
	InterBold []byte
	//go:embed NotoSansArabic.ttf
	NotoSansArabic []byte
	//go:embed NotoSansHebrew.ttf
	NotoSansHebrew []byte
	//go:embed NotoSansDevanagari.ttf
	NotoSansDevanagari []byte
)
