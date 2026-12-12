// Package fonts embeds the faces of the shaped text path
// (plugins/text/shape). Inter matches the gogpu/ui default face, so Latin
// text in a shaped line looks like the rest of the UI. Noto Sans Arabic and
// Noto Sans Hebrew are variable fonts. All four are under the SIL Open Font
// License 1.1 (OFL.txt); README.md records their provenance.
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
)
