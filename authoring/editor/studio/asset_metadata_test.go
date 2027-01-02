package studio

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

func TestMetadataSheet(t *testing.T) {
	s := pictureStudio(t)
	s.assetPanel.selectFile(pic1)
	s.click("assets/more")
	s.click("menu/Asset metadata")
	s.sheetRow("Go name")
	s.must(s.sheet.enter("Lighthouse"))
	s.sheetRow("Tags")
	s.must(s.sheet.enter("coast, storm"))
	s.sheetRow("Save and generate Go references")
	s.wait()
	if s.assetPanel.problem {
		t.Fatal(s.assetPanel.note)
	}
	code := string(s.read(browser.AssetRefsFile))
	if !strings.Contains(code, "Lighthouse()") || !strings.Contains(code, `case "coast"`) {
		t.Fatal(code)
	}
}
