package studio

import (
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestModelReviewStudio(t *testing.T) {
	s := pictureStudio(t)
	root, err := os.OpenRoot(s.root)
	s.must(err)
	defer root.Close()
	tri, err := browser.ImportFile(t.Context(), root, "assets/one", "../panels/browser/testdata/import/tri.gltf")
	s.must(err)
	s.assetOp("Refreshing", nil)
	s.wait()
	s.assetPanel.show(tri.Path)
	s.openImportSettings()
	s.sheetRow("Model parts")
	s.wait()
	if s.sheet == nil || s.sheet.name != "model-review" {
		t.Fatal(s.assetPanel.note)
	}
	s.paint(s.size)
	s.sheet.rows("mesh/")[0].do()
	s.sheetRow("Go name")
	if s.sheet.enter("bad identifier") == nil {
		t.Fatal("unsafe identifier")
	}
	s.must(s.sheet.enter("Sign"))
	s.sheet.foot[0].do()
	s.sheet.foot[0].do()
	s.wait()
	if !strings.Contains(string(s.read(tri.Path+".meta")), "Sign") {
		t.Fatal("missing name", s.assetPanel.note)
	}
	s.execute(platform.KeyZ, true)
	s.wait()
	if strings.Contains(string(s.read(tri.Path+".meta")), "Sign") {
		t.Fatal("undo", s.assetPanel.note)
	}
}
