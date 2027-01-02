package project

import (
	"os"
	"strings"
	"testing"
)

func TestBuildChecksStagedTerrain(t *testing.T) {
	root := t.TempDir()
	if err := CreateFrom(root, "Ground", "lift"); err != nil {
		t.Fatal(err)
	}
	files, err := gameFiles(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	const scene = `{"schema_version":1,"entities":[{"id":"0193a000-0000-7000-8000-000000000001","components":{
		"worlds.terrain":{"landscape":["{\"mode\":\"river\",\"radius\":4}","0 0 -100","10 0 -200"]}
	}}]}`
	for _, test := range []struct{ point, want string }{
		{"10 0 -200", ""},
		{"10 0 200", "negative height"},
		{"300000 0 -200", "work budget"},
		{"oops", "row 3"},
	} {
		writeFiles(t, root, map[string]string{FirstScene: strings.Replace(scene, "10 0 -200", test.point, 1)})
		err := checkGameScripts(t.Context(), root, files)
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), FirstScene)) {
			t.Errorf("point %q: wanted %q in %v", test.point, test.want, err)
		}
	}
}
