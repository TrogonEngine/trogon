package uiscreen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func catalogue(t *testing.T, name, text string) (root, file string, now func() string) {
	t.Helper()
	root, file = t.TempDir(), "locale/"+name
	path := filepath.Join(root, "locale", name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
	return root, file, func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func plain(s string) Message { return Message{Found: true, Text: s} }

// Only the one value changes, whatever the file looks like, and undoing it
// brings every byte back.
func TestWriteMessage(t *testing.T) {
	const odd = "\r\n{ \"z\":\"Z\",\r\n\t\"a.b\"  :  \"\\u00c4 <1>\" , \"n\": {\"one\": \"{count} day\", \"other\": \"{count} days\"},\r\n\t\"last\": \"end\"}\r\n\r\n"
	for _, c := range []struct{ name, text, key, now, want string }{
		{"change", odd, "a.b", "say \"<hi>\" \\ ü\n{x}", strings.Replace(odd, `"\u00c4 <1>"`, `"say \"<hi>\" \\ ü\n{x}"`, 1)},
		{"add", odd, "new", "N", strings.Replace(odd, `"end"`, "\"end\",\r\n\t\"new\": \"N\"", 1)},
		{"add to one", "{\n    \"a\": \"A\"\n}\n", "b", "B", "{\n    \"a\": \"A\",\n    \"b\": \"B\"\n}\n"},
		{"add to one line", `{"a":"A","b":"B"}`, "c", "C", `{"a":"A","b":"B","c":"C"}`},
		{"add to none", "{}\n", "a", "A", "{\n  \"a\": \"A\"\n}\n"},
		{"the last of two counts", `{"a": "1", "a": "2"}`, "a", "3", `{"a": "1", "a": "3"}`},
	} {
		root, file, now := catalogue(t, "de.json", c.text)
		was, err := ReadMessage(root, file, c.key)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if err := WriteMessage(root, file, c.key, was, plain(c.now)); err != nil {
			t.Fatal(c.name, err)
		}
		if now() != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, now(), c.want)
		}
		if m, err := ReadMessage(root, file, c.key); err != nil || m.Text != c.now {
			t.Errorf("%s: it reads %q, %v", c.name, m.Text, err)
		}
		back := c.text
		if strings.HasPrefix(c.name, "change") { // the same text, escaped less
			back = strings.Replace(c.text, `\u00c4`, "Ä", 1)
		}
		if err := WriteMessage(root, file, c.key, plain(c.now), was); err != nil || now() != back {
			t.Errorf("%s, undone: %v\n%q", c.name, err, now())
		}
		if info, err := os.Stat(filepath.Join(root, file)); err != nil || info.Mode().Perm() != 0o644 {
			t.Error("other permissions: ", info.Mode(), err)
		}
		if all, _ := os.ReadDir(filepath.Join(root, "locale")); len(all) != 1 {
			t.Error("files left behind: ", all)
		}
	}
	// The first of several goes with its comma.
	root, file, now := catalogue(t, "de.json", "{\n  \"a\": \"A\",\n  \"b\": \"B\"\n}")
	if err := WriteMessage(root, file, "a", plain("A"), Message{}); err != nil || now() != "{\n  \"b\": \"B\"\n}" {
		t.Error(err, now())
	}
}

func TestWriteMessageRefusals(t *testing.T) {
	refuse := func(name, text, key string, was, now Message, want string) {
		t.Helper()
		root, file, disk := catalogue(t, name, text)
		err := WriteMessage(root, file, key, was, now)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
		if disk() != text {
			t.Errorf("%q: it wrote %q", want, disk())
		}
	}
	refuse("de.json", "{\n \"a\": \"A\",\n \"b\" \"B\"}", "a", plain("A"), plain("x"), "line 3")
	refuse("de.json", `["a"]`, "a", plain("A"), plain("x"), "mistake")
	refuse("de.json", `{"a": 3}`, "a", plain("A"), plain("x"), "mistake")
	refuse("de.json", `{"a": "A"} x`, "a", plain("A"), plain("x"), "mistake")
	refuse("de.json", `{"a": "theirs"}`, "a", plain("A"), plain("x"), "another program")
	refuse("de.json", `{"a": "theirs"}`, "a", Message{}, plain("x"), "another program")
	refuse("de.json", `{"a": "A"}`, "a", plain("A"), plain(""), "empty")
	refuse("de.json", `{"a": "A"}`, "a", plain("A"), plain(strings.Repeat("x", 17<<10)), "limit")
	refuse("de.json", `{"a": {"other": "A"}}`, "a", Message{Found: true, Forms: []string{"other"}}, plain("x"), "plural forms")
	refuse("pt_br.json", `{"a": "A"}`, "a", plain("A"), plain("x"), "language")

	root, file, _ := catalogue(t, "de.json", `{"a": "A"}`)
	if err := os.Remove(filepath.Join(root, file)); err != nil {
		t.Fatal(err)
	}
	if err := WriteMessage(root, file, "a", plain("A"), plain("x")); err == nil || !strings.Contains(err.Error(), "no longer there") {
		t.Error(err)
	}
	if err := WriteMessage(root, "../de.json", "a", plain("A"), plain("x")); err == nil {
		t.Error("it writes outside the project")
	}
}

// What another program wrote to the rest of the file stays.
func TestWriteMessageKeepsOtherChanges(t *testing.T) {
	root, file, now := catalogue(t, "de.json", `{"a": "A", "b": "B"}`)
	was, err := ReadMessage(root, file, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, file), []byte(`{"c": "C", "b": "other", "a": "A"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteMessage(root, file, "a", was, plain("x")); err != nil || now() != `{"c": "C", "b": "other", "a": "x"}` {
		t.Error(err, now())
	}
}
