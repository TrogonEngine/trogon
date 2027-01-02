package studio

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
)

// setMessage changes a text in a language file for UI Design. The languages
// are those of all screens, so that each one shows the new text from now on.
func (e *studio) setMessage(done, file, key string, was, now uiscreen.Message) error {
	err := uiscreen.WriteMessage(e.root, file, key, was, now)
	if err != nil && !errors.Is(err, uiscreen.ErrMessageChanged) {
		return err
	}
	// After a change by another program, the canvas shows what is there now.
	if bad := e.readLocales(); bad != nil {
		e.fail(fmt.Errorf("a language file cannot be read: %w", bad))
	} else if err == nil {
		e.checkTexts(done)
	}
	e.painted = image.Point{} // the status line is Studio's
	return err
}

// readLocales reads the language files again and keeps the language that shows.
// One that has a mistake now stays as it was.
func (e *studio) readLocales() error {
	d := &e.design
	all, err := uiscreen.Locales(os.DirFS(filepath.Join(e.root, uiscreen.LocaleDir)))
	if err == nil && len(all) == 0 {
		return errors.New("en.json is no longer there")
	}
	if err != nil {
		for i, l := range d.locales {
			if k := slices.IndexFunc(all, func(x uiscreen.Locale) bool { return x.Name == l.Name }); k >= 0 {
				d.locales[i] = all[k]
			}
		}
		return err
	}
	if len(d.locales) > 0 {
		name := d.locales[d.locale].Name
		d.locale = max(0, slices.IndexFunc(all, func(l uiscreen.Locale) bool { return l.Name == name }))
	}
	d.locales = all
	return nil
}

// checkTexts says what was done, and whether the screen still fits in every language.
func (e *studio) checkTexts(done string) {
	d := &e.design
	e.status = done + "    /    Fits in every language"
	if all := d.s.Check(d.locales); len(all) > 0 {
		e.status = done + "    /    " + all[0]
		if len(all) > 1 {
			e.status += fmt.Sprintf("    /    and %d more", len(all)-1)
		}
	}
}
