package studio

import (
	"bytes"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestAssetFolderReview(t *testing.T) {
	s := pictureStudio(t)
	s.size = image.Pt(960, 600)
	ui := s.assetPanel
	ui.mark([]string{pic1, pic2})
	s.moveSheet()
	s.click("sheet/folder/assets/one")
	if b, ok := s.button("sheet/foot/Move here"); !ok || !b.disabled {
		t.Fatal("offered the current folder")
	}
	s.editSheet("nowhere")
	if b, ok := s.button("sheet/foot/Move here"); !ok || !b.disabled {
		t.Fatal("offered an empty search")
	}
	s.editSheet("two")
	s.click("sheet/folder/assets/two")
	if s.sheet == nil || !s.exists(pic1) || ui.busy() {
		t.Fatal("selecting a folder started the move")
	}
	s.click("sheet/foot/Move here")
	s.wait()
	if !s.exists("assets/two/checker.png") || !s.exists("assets/two/checker 2.png") || s.exists(pic1) {
		t.Fatal(ui.note)
	}
	s.execute(platform.KeyZ, true)
	s.wait()
	if !s.exists(pic1) || !s.exists(pic2) {
		t.Fatal("undo", ui.note)
	}
}

func TestAssetReviewTrashAndLinks(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	ui.mark([]string{pic1, pic2})
	s.askDelete()
	s.wait()
	s.paint(s.size)
	s.sheetKey(platform.KeyEnter, false)
	if s.sheet == nil || ui.busy() || !s.exists(pic1) || !s.exists(pic2) {
		t.Fatal("Enter in the review list approved deletion")
	}
	s.click("sheet/foot/Cancel")
	ui.show("parts/hair_a.gltf")
	s.askDelete()
	s.wait()
	s.click("sheet/used/guide.character/assets")
	if s.sheet != nil || ui.file != "guide.character" || !s.exists("parts/hair_a.gltf") {
		t.Fatal("cannot reveal a dependency", ui.file)
	}
	s.showLinks()
	s.wait()
	typeSheet(s.studio, "hair_a")
	if len(s.sheet.all) != 2 || !s.sheet.all[0].heading || s.sheet.all[1].id != "parts/hair_a.gltf" {
		t.Fatal(s.sheet.all)
	}
	s.sheetKey(platform.KeyEnter, false)
	if ui.file != "parts/hair_a.gltf" {
		t.Fatal(ui.file)
	}
}

func TestAssetReviewImportQueue(t *testing.T) {
	s := pictureStudio(t)
	s.size = image.Pt(960, 600)
	s.askImport()
	if b, ok := s.button("sheet/foot/Import"); !ok || !b.disabled {
		t.Fatal("empty queue")
	}
	paths := []string{"../panels/browser/testdata/import/checker.png", "../panels/browser/testdata/import/tri.gltf", "remove.png"}
	s.editSheet(s.sheet.paste(strings.Join(paths[:2], "\n")))
	s.editSheet(s.sheet.text + s.sheet.paste(paths[2]))
	if got := browser.ImportPaths(s.sheet.text); !slices.Equal(got, paths) {
		t.Fatal(got)
	}
	s.click("sheet/import/1/close")
	if got := browser.ImportPaths(s.sheet.text); !slices.Equal(got, []string{paths[0], paths[2]}) {
		t.Fatal(got)
	}
	s.click("sheet/foot/Clear list")
	if s.sheet.text != "" || s.assetPanel.busy() {
		t.Fatal("clearing the queue started a job")
	}
	s.editSheet(paths[0])
	s.click("sheet/foot/Import")
	s.wait()
	if !s.exists("assets/one/checker 5.png") || s.assetPanel.problem {
		t.Fatal(s.assetPanel.note)
	}
}

func TestAssetReviewDraft(t *testing.T) {
	s := pictureStudio(t)
	s.assetPanel.show(pic1)
	original := s.read(pic1 + ".meta")
	s.openImportSettings()
	if b, ok := s.button("sheet/import-settings/reset"); !ok || !b.disabled {
		t.Fatal("defaults")
	}
	s.click("sheet/import-settings/max_size")
	s.click("sheet/import-max_size/512")
	s.click("sheet/import-settings/reset")
	if b, ok := s.button("sheet/import-settings/reset"); !ok || !b.disabled {
		t.Fatal("reset failed")
	}
	for _, row := range s.sheet.all {
		if row.id == "max_size" && row.note != "As large as it is" {
			t.Fatal(row.note)
		}
	}
	s.click("sheet/foot/Cancel")
	if !bytes.Equal(original, s.read(pic1+".meta")) || len(s.fileSteps) > 0 {
		t.Fatal("edited metadata without reimport")
	}
	s.askMove()
	for _, invalid := range []string{"../outside.png", "assets/one/image.gltf", pic1, "/absolute.png"} {
		s.editSheet(invalid)
		if b, ok := s.button("sheet/foot/Continue"); !ok || !b.disabled {
			t.Fatal(invalid)
		}
		s.sheetKey(platform.KeyEnter, false)
		if s.sheet == nil || s.sheet.problem == "" {
			t.Fatal("invalid path accepted", invalid)
		}
	}
	s.editSheet("assets/one/Mar")
	if dest, problem := s.sheet.fileForm.destination(s.sheet.text); dest != "assets/one/Mar.png" || problem != "" {
		t.Fatal(dest, problem)
	}
	s.closeSheet()
	s.askNewAsset("material", ".material")
	for _, text := range []string{"Pedra", "Pedra.material"} {
		if dest, problem := s.sheet.fileForm.destination(text); dest != "assets/one/Pedra.material" || problem != "" {
			t.Fatal(dest, problem)
		}
	}
}

func TestAssetImpactReturnFocus(t *testing.T) {
	for _, timing := range []string{"before repaint", "after repaint"} {
		t.Run(timing, func(t *testing.T) {
			s := newAssetStudio(t)
			s.userDir = t.TempDir()
			s.click("assets/open")
			s.wait()
			s.click("assets/crumb/.")
			s.click("assets/folder/parts")
			const file = "parts/hair_a.gltf"
			s.click("assets/file/" + file)
			s.execute(platform.KeyEnter, true)
			for range len(s.buttons) {
				if s.access.focus == "assets/more" {
					break
				}
				s.execute(platform.KeyRight, false)
			}
			s.paint(s.size)
			if s.access.focus != "assets/more" {
				t.Fatal("cannot focus More")
			}
			s.execute(platform.KeyEnter, false)
			s.paint(s.size)
			if s.menu == nil {
				t.Fatal("no file menu")
			}
			for range s.menu.items {
				s.execute(platform.KeyDown, false)
				if s.menu.items[s.menu.index].label == "Delete" {
					break
				}
			}
			if s.menu.items[s.menu.index].label != "Delete" {
				t.Fatal("missing Delete action")
			}
			s.execute(platform.KeyEnter, false)
			if timing == "after repaint" {
				s.paint(s.size)
			}
			s.wait()
			s.paint(s.size)
			if s.sheet == nil || s.sheet.name != "used" || !s.sheet.readOnly {
				t.Fatal("expected a read-only dependency list")
			}
			s.execute(platform.KeyEscape, false)
			s.paint(s.size)
			if s.sheet != nil || s.assetPanel.file != file || len(s.fileSteps) != 0 || !s.exists(file) {
				t.Fatal("closing review changed the selection or files")
			}
			if s.access.focus != "assets/more" {
				t.Fatalf("focus after closing review = %q, want assets/more", s.access.focus)
			}
		})
	}
}
