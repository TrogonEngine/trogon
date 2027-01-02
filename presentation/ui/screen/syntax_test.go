package screen

import (
	"errors"
	"strings"
	"testing"
)

const pause = `// Pause menu, bottom right.

Column { // the panel
    property title: "Paused"
    id: pause
    anchor: bottomRight
    padding: [16, 24]

    Text { id: title; text: title; style: title }

    // Main actions

    // in reading order
    Button { id: resume; textKey: "menu.resume"; action: game.resume; width: 240 }
    Button { id: settings; textKey: "menu.settings"; action: menu.settings } // needs sliders

    Row {
        gap: -8.50 /* overlap */
        Spacer {}
        // nothing else yet
    }
} // pause
// end
`

func TestFormatKeepsTheFile(t *testing.T) {
	f, err := Parse("pause.screen", pause)
	if err != nil {
		t.Fatal(err)
	}
	if got := Format(f); got != pause {
		t.Errorf("formatted:\n%s\nwant:\n%s", got, pause)
	}
}

func TestFormat(t *testing.T) {
	for name, tt := range map[string][2]string{
		"spacing":            {"Row{gap:4;Text{text:\"a\"}}", "Row { gap: 4; Text { text: \"a\" } }\n"},
		"blank lines":        {"Row {\n\n\n gap: 4\n\n\n\n width: 5\n\n}", "Row {\n    gap: 4\n\n    width: 5\n}\n"},
		"comment in a value": {"Row {\n gap: /* a */ 4 // b\n}", "Row {\n    gap: 4 /* a */ // b\n}\n"},
		"comment breaks a line": {"Row { gap: 4; /* a */ width: 5 }",
			"Row {\n    gap: 4\n    /* a */\n    width: 5\n}\n"},
		"comment before the brace": {"Row // a\n{ gap: 4 }", "Row {\n    // a\n    gap: 4\n}\n"},
		"long line": {"Row { " + strings.Repeat("aaaaaaaaaa: 1; ", 10) + "}",
			"Row {\n" + strings.Repeat("    aaaaaaaaaa: 1\n", 10) + "}\n"},
		"letters and escapes": {`Text { text: "Olá \"você\"\n→\x00" }`, `Text { text: "Olá \"você\"\n→\x00" }` + "\n"},
		"windows line ends":   {"Row {\r\n gap: 4 // a\r\n}\r\n", "Row {\n    gap: 4 // a\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Parse("", tt[0])
			if err != nil {
				t.Fatal(err)
			}
			if got := Format(f); got != tt[1] {
				t.Errorf("formatted:\n%s\nwant:\n%s", got, tt[1])
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	for src, want := range map[string]string{
		"":                                     "1:1: expected a widget such as Column, found the end of the file",
		"Row":                                  "1:4: expected { after Row, found the end of the file",
		"Row {\n  gap: 4\n":                    "1:1: Row has no closing }",
		"Row {\n  gap:\n  Text {}\n}":          "2:3: gap has no value",
		"Row { gap: }":                         "1:7: gap has no value",
		"Row { gap: 4 width: 5 }":              "1:14: expected ; or a new line, found width",
		"Row { gap 4 }":                        "1:11: expected : or { after gap, found 4",
		"Row { gap = 4 }":                      "1:11: expected : or { after gap, found =",
		"Row { text: 'a' }":                    `1:13: write text in double quotes: "like this"`,
		"Row { text: \"a }":                    "1:13: literal not terminated",
		"Row { gap: 0x10 }":                    "1:12: 0x10 is not a plain number",
		"Row { gap: -a }":                      "1:12: expected a number after -, found a",
		"Row { gap: a. }":                      "1:15: expected a name after ., found }",
		"Row { gap: [1 2] }":                   "1:15: expected , or ], found 2",
		"Row {}\nRow {}":                       "2:1: a screen has one widget at the top, so Row must go inside Row",
		strings.Repeat("Row { ", 300):          "1:1201: nested more than 200 deep",
		"Row { a: " + strings.Repeat("[", 300): "1:209: nested more than 200 deep",
	} {
		_, err := Parse("a.screen", src)
		var e *Error
		if !errors.As(err, &e) {
			t.Errorf("%.30q: no error, want %s", src, want)
		} else if got := err.Error(); got != "a.screen:"+want {
			t.Errorf("%.30q:\n got %s\nwant a.screen:%s", src, got, want)
		}
	}
}

// FuzzParse: no input crashes the reader, formatting is stable, and it
// loses no comment.
func FuzzParse(f *testing.F) {
	f.Add(pause)
	f.Add("Row { /* a */ } // b")
	f.Add("Row { a: [1, \"b\", [c.d]] /* x\ny */; b: 2 }")
	f.Fuzz(func(t *testing.T, src string) {
		a, err := Parse("", src)
		if err != nil {
			return
		}
		once := Format(a)
		b, err := Parse("", once)
		if err != nil {
			t.Fatalf("%v in the formatted file:\n%s", err, once)
		}
		if twice := Format(b); twice != once {
			t.Fatalf("formatting again changed the file:\n%s\nto:\n%s", once, twice)
		}
		if x, y := comments(a), comments(b); x != y {
			t.Fatalf("comments changed from %q to %q", x, y)
		}
	})
}

// comments returns all comments of a file in order, without spaces, which
// formatting may change between them.
func comments(f *File) string {
	var b strings.Builder
	add := func(all ...string) {
		for _, c := range all {
			b.WriteString(strings.Join(strings.Fields(c), ""))
		}
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		add(n.Open)
		for _, it := range n.Items {
			add(it.Before...)
			if it.Child != nil {
				walk(it.Child)
			}
			add(it.After)
		}
		add(n.End...)
	}
	add(f.Before...)
	walk(f.Root)
	add(f.After)
	add(f.End...)
	return b.String()
}
