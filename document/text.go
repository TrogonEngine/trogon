package document

import (
	"encoding/json"

	"github.com/trogonengine/core"
)

// TextJournal journals a screen file of package ui/screen, which is text and
// not JSON. The journal holds the whole text as one JSON value, and
// everything else is a [FileJournal].
type TextJournal struct{ *FileJournal }

type textRecord struct {
	Text string `json:"text"`
}

func wrapText(text string) []byte {
	data, _ := json.Marshal(textRecord{text}) // a struct of a string always marshals
	return data
}

// OpenTextJournal journals the screen file name, relative to root. text is
// what the file holds now.
func OpenTextJournal(app *core.App, root, name, text string, recovery Recovery) (*TextJournal, error) {
	j, err := OpenScreenJournal(app, root, name, wrapText(text), recovery)
	if err != nil {
		return nil, err
	}
	return &TextJournal{j}, nil
}

// Text returns the text with all edits.
func (t *TextJournal) Text() (string, error) {
	data, err := t.Current()
	if err != nil {
		return "", err
	}
	return unwrapText(data)
}

// BaseText is the last saved screen, even when recovery found a newer
// version on disk. It is the reference for detecting an external edit.
func (t *TextJournal) BaseText() (string, error) {
	return unwrapText(t.Base())
}

func unwrapText(data []byte) (string, error) {
	var r textRecord
	err := json.Unmarshal(data, &r)
	return r.Text, err
}

// Edit records a new text as one step.
func (t *TextJournal) Edit(label, text string) error {
	return t.FileJournal.Edit(label, wrapText(text))
}

// Save marks a text as saved once publish has written it. A confirmed
// external overwrite needs publication even when the journal is clean.
func (t *TextJournal) Save(text string, publish func() error) error {
	return t.FileJournal.save(wrapText(text), publish, true)
}
