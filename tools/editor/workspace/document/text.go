package document

import (
	"encoding/json"

	"github.com/trogonengine/trogon/foundation/core"
)

// TextJournal journals a screen file of package presentation/ui/screen, which is text and
// not JSON. The journal holds the whole text as one JSON value, and
// everything else is a [FileJournal].
type TextJournal struct{ *FileJournal }

type textRecord struct {
	Text  string `json:"text"`
	Draft *Draft `json:"draft,omitempty"`
}

// Draft is another file that is being edited with the screen, such as a look,
// and has changes that are not saved.
type Draft struct {
	Name string `json:"name"`
	Disk string `json:"disk"` // what the file held when the changes were begun
	Text string `json:"text"`
}

func wrapText(text string, draft *Draft) []byte {
	data, _ := json.Marshal(textRecord{text, draft}) // a struct of strings always marshals
	return data
}

// OpenTextJournal journals the screen file name, relative to root. text is
// what the file holds now.
func OpenTextJournal(app *core.App, root, name, text string, recovery Recovery) (*TextJournal, error) {
	j, err := OpenScreenJournal(app, root, name, wrapText(text, nil), recovery)
	if err != nil {
		return nil, err
	}
	return &TextJournal{j}, nil
}

// Text returns the text with all edits, and the draft of another file or nil.
func (t *TextJournal) Text() (string, *Draft, error) {
	data, err := t.Current()
	if err != nil {
		return "", nil, err
	}
	return unwrapText(data)
}

// BaseText is the last saved screen, even when recovery found a newer
// version on disk. It is the reference for detecting an external edit.
func (t *TextJournal) BaseText() (string, error) {
	text, _, err := unwrapText(t.Base())
	return text, err
}

func unwrapText(data []byte) (string, *Draft, error) {
	var r textRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return "", nil, err
	}
	return r.Text, r.Draft, nil
}

// Edit records a new text as one step. draft may be nil.
func (t *TextJournal) Edit(label, text string, draft *Draft) error {
	return t.FileJournal.Edit(label, wrapText(text, draft))
}

// Save marks a text as saved once publish has written it. A confirmed
// external overwrite needs publication even when the journal is clean.
func (t *TextJournal) Save(text string, publish func() error) error {
	return t.FileJournal.save(wrapText(text, nil), publish, true)
}
