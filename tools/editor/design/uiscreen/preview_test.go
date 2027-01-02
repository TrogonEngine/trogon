package uiscreen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

func TestPreviewInputs(t *testing.T) {
	for _, bad := range []string{
		`{"numbers":{"music":false}}`, `{"numbers":{"music":null}}`, `{"text":{"x":"a","x":"b"}}`,
		`{"actions":["open.settings","open.settings"]}`, `{"actions":["shell command"]}`,
		`{"player":{"health":101}}`, `{"player":{"items":[{"name":"Berry","count":-1}]}}`,
		`{"player":{},"text":{"player.health":"full"}}`, `{"flags":{"on":true},"actions":["on"]}`,
		`{"program":"command"}`, `null`, strings.Repeat(" ", maxPreviewBytes) + "{}",
	} {
		if _, err := parsePreview([]byte(bad), nil); err == nil {
			t.Fatal("accepted bad preview", bad)
		}
	}
}

func TestPreviewLocalActions(t *testing.T) {
	var records []string
	d, err := parsePreview([]byte(`{
 "numbers":{"music":0.75},"flags":{"visible":true},"text":{"title":"Paused"},
 "actions":["game.resume","open.settings","game.quit"],
 "player":{"health":90,"items":[{"name":"Tea","count":1,"heal":20}]}
 }`), func(s string) { records = append(records, s) })
	if err != nil {
		t.Fatal(err)
	}
	files := game.Files(fstest.MapFS{"pause.screen": {Data: []byte(`PauseMenu { id: menu; title: title }`)}})
	view := screen.Open("pause.screen", screen.Options{Files: files, Data: d})
	if view.Err() != nil || view.Widget("menu.resume") == nil {
		t.Fatal(view.Err())
	}
	d.Actions["game.resume"]()
	d.Values["player.items"].(screen.Items)[0]["use"].(func())()
	d.Actions["inventory.use"]()
	if len(records) != 3 || records[0] != "game.resume" || records[2] != "inventory.use · Empty" || d.Values["player.health"].(state.ReadonlySignal[float64]).Get() != 1 {
		t.Fatal(records)
	}
}
