package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildChecksStagedAnimation(t *testing.T) {
	root := t.TempDir()
	if err := CreateFrom(root, "Travel", "lift"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, FirstScene))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(raw), `"gameplay.script": {"file": "scripts/lift.tmod"}`, `"gameplay.animation": {"clip":"travel"}`, 1)
	writeFiles(t, root, map[string]string{FirstScene: src})
	check := func(want string) {
		t.Helper()
		files, err := gameFiles(os.DirFS(root))
		if err != nil {
			t.Fatal(err)
		}
		err = checkGameScripts(t.Context(), root, files)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("want %q in %v", want, err)
		}
	}
	check("travel")
	const good = `{"fps":30,"frames":3,"tracks":[{"component":"world.transform","field":"position","keys":[{"frame":2,"value":[1,2,3]}]}]}`
	for _, test := range [][3]string{{"world.transform", "game.stats", "missing game.stats"}, {"position", "badfield", "badfield"}, {"frame\":2", "frame\":3", "timing"}, {"", "", ""}} {
		writeFiles(t, root, map[string]string{"animations/travel.clip": strings.Replace(good, test[0], test[1], 1)})
		check(test[2])
	}

	writeFiles(t, root, map[string]string{FirstScene: strings.Replace(src, `"clip":"travel"`, `"clip":"travel","target":"door"`, 1)})
	check("unknown animation target")
	const pair = `{"fps":30,"frames":3,"tracks":[{"component":"game.stats","field":"health","keys":[{"frame":0,"value":2}]}],"targets":[{"name":"door","tracks":[{"component":"world.transform","field":"position","keys":[{"frame":2,"value":[1,2,3]}]}]}]}`
	writeFiles(t, root, map[string]string{"animations/travel.clip": pair})
	check("")
	writeFiles(t, root, map[string]string{"animations/travel.clip": strings.Replace(pair, "position", "badfield", 1)})
	check("badfield")
}
