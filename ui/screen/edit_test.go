package screen

import (
	"math/rand/v2"
	"testing"
)

const menu = `// Pause menu
Column {
    gap: 8 // between buttons

    // The title
    Text { text: "Paused" }
    // Goes back
    Button { id: resume; text: "Resume" } // first
    Row {
        Text { text: "a" }
    }
    // the end
}
`

func TestEdit(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(f *File)
		want string
	}{
		{"set changes in place", func(f *File) { f.Root.Set("gap", NumberValue(4)) }, `// Pause menu
Column {
    gap: 4 // between buttons

    // The title
    Text { text: "Paused" }
    // Goes back
    Button { id: resume; text: "Resume" } // first
    Row {
        Text { text: "a" }
    }
    // the end
}
`},
		{"set adds after the properties, and an id first", func(f *File) {
			f.Root.Set("padding", NumberValue(2))
			f.Root.Set("id", NameValue("menu"))
			f.Root.Kids()[0].Set("id", NameValue("title"))
		}, `// Pause menu
Column {
    id: menu
    gap: 8 // between buttons
    padding: 2

    // The title
    Text { id: title; text: "Paused" }
    // Goes back
    Button { id: resume; text: "Resume" } // first
    Row {
        Text { text: "a" }
    }
    // the end
}
`},
		{"remove keeps the comment above", func(f *File) { f.Remove(f.Root.Kids()[1]); f.Root.Unset("gap"); f.Root.Unset("no") }, `// Pause menu
Column {
    // The title
    Text { text: "Paused" }
    // Goes back
    Row {
        Text { text: "a" }
    }
    // the end
}
`},
		{"move into another", func(f *File) { f.Move(f.Root.Kids()[1], f.Root.Kids()[2], 0) }, `// Pause menu
Column {
    gap: 8 // between buttons

    // The title
    Text { text: "Paused" }
    Row {
        // Goes back
        Button { id: resume; text: "Resume" } // first
        Text { text: "a" }
    }
    // the end
}
`},
		{"move down among siblings", func(f *File) { f.Move(f.Root.Kids()[0], f.Root, 2) }, `// Pause menu
Column {
    gap: 8 // between buttons
    // Goes back
    Button { id: resume; text: "Resume" } // first

    // The title
    Text { text: "Paused" }
    Row {
        Text { text: "a" }
    }
    // the end
}
`},
		{"not into itself", func(f *File) {
			row := f.Root.Kids()[2]
			if f.Move(row, row.Kids()[0], 0) || f.Move(row, row, 0) || f.Remove(f.Root) {
				t.Error("want no change")
			}
		}, menu},
		{"insert", func(f *File) {
			x, _ := Parse("", `Divider {}`)
			f.Root.Insert(99, x.Root)
			f.Root.Kids()[0].Insert(0, x.Root.Clone())
		}, `// Pause menu
Column {
    gap: 8 // between buttons

    // The title
    Text { text: "Paused"; Divider {} }
    // Goes back
    Button { id: resume; text: "Resume" } // first
    Row {
        Text { text: "a" }
    }
    Divider {}
    // the end
}
`},
	} {
		f, err := Parse("", menu)
		if err != nil {
			t.Fatal(err)
		}
		c.edit(f)
		if got := Format(f); got != c.want {
			t.Errorf("%s:\n%s", c.name, got)
		}
	}
}

// Whatever is moved where, nothing is lost and the file still parses.
func TestMoveLosesNothing(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	f, _ := Parse("", menu)
	count := func() (n int) { f.Root.Walk(func(*Node) bool { n++; return true }); return n }
	nodes := func() (all []*Node) {
		f.Root.Walk(func(n *Node) bool { all = append(all, n); return true })
		return all
	}
	want := count()
	for range 2000 {
		all := nodes()
		n := all[rnd.IntN(len(all))]
		f.Move(n, all[rnd.IntN(len(all))], rnd.IntN(5))
		if p, ok := f.PathOf(n); !ok || f.At(p) != n {
			t.Fatal("the path of a moved node is wrong")
		}
		g, err := Parse("", Format(f))
		if err != nil || count() != want || Format(g) != Format(f) {
			t.Fatalf("%v\n%s", err, Format(f))
		}
	}
	if f.At(Path{9}) != nil {
		t.Error("want no node")
	}
}

func TestWrapRootKeepsDeclarations(t *testing.T) {
	f, err := Parse("a.screen", "Text { property title; text: title }")
	if err != nil {
		t.Fatal(err)
	}
	old := f.Root
	root := f.WrapRoot("Column")
	if f.Root != root || root.Type != "Column" || len(root.Items) != 2 || !root.Items[0].Property || root.Items[1].Child != old || len(old.Items) != 1 || old.Get("text").Text != "title" {
		t.Fatalf("unexpected wrapped tree: %v", root)
	}
}
