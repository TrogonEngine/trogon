package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// A line copied intact still has a valid checksum. Its original position
// must be verified before applying the edit or advancing the undo cursor.
func TestJournalMisplacedRecords(t *testing.T) {
	for _, op := range []string{"duplicate", "swap", "omit", "length"} {
		t.Run(op, func(t *testing.T) {
			a, root, _ := fixture(t)
			d := openRoom(t, a, root, false)
			for i := 2; i <= 4; i++ {
				must(t, d.Edit("drag", move(float32(i))))
			}
			must(t, d.Close())
			path := d.journal.path
			lines := bytes.SplitAfter(readPart(t, path), []byte{'\n'})
			if len(lines) != 4 {
				t.Fatal(len(lines))
			}
			switch op {
			case "duplicate":
				lines[1] = lines[0]
			case "swap":
				lines[1], lines[2] = lines[2], lines[1]
			case "omit":
				lines = append(lines[:1], lines[2:]...)
			case "length":
				var env map[string]json.RawMessage
				must(t, json.Unmarshal(lines[1], &env))
				env["Size"] = json.RawMessage("1")
				data, err := json.Marshal(env)
				must(t, err)
				lines[1] = append(data, '\n')
			}
			must(t, os.WriteFile(path, bytes.Join(lines, nil), 0600))
			if _, err := Open(a, root, "room.scene", true); err == nil || !strings.Contains(err.Error(), "journal record 2") {
				t.Fatalf("accepted damaged journal or stopped at wrong boundary: %v", err)
			}
			d, err := OpenWithRecovery(a, root, "room.scene", Recovery{Safe: true})
			must(t, err)
			if position(d) != 2 || d.journal.count != 1 || d.RecoveryReport() == "" {
				t.Fatal(position(d), d.journal.count, d.RecoveryReport())
			}
			must(t, d.Edit("replacement", move(8)))
			must(t, d.Close())
			d = openRoom(t, a, root, true)
			if position(d) != 8 {
				t.Fatal(position(d))
			}
			must(t, d.Undo())
			if position(d) != 2 {
				t.Fatal(position(d))
			}
			must(t, d.Close())
		})
	}
}

func TestJournalMixedFraming(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("legacy", move(2)))
	must(t, d.Close())
	path := d.journal.path
	r, err := decodeAt(readPart(t, path), 0)
	must(t, err)
	r.Position = 0
	raw, err := json.Marshal(r)
	must(t, err)
	old, err := json.Marshal(envelope{Data: raw, Hash: sha256.Sum256(raw)})
	must(t, err)
	must(t, os.WriteFile(path, append(old, '\n'), 0600))
	d = openRoom(t, a, root, true)
	must(t, d.Edit("current", move(3)))
	must(t, d.Save())
	must(t, d.Undo())
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 2 {
		t.Fatal(position(d))
	}
	must(t, d.Undo())
	if position(d) != 1.5 {
		t.Fatal(position(d))
	}
	must(t, d.Redo())
	must(t, d.Redo())
	if position(d) != 3 || d.Dirty() {
		t.Fatal(position(d), d.Dirty())
	}
	must(t, d.Close())
}
