package standalone

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

func reimportMaterial(ctx context.Context, project, target, source string) error {
	root, err := os.OpenRoot(filepath.Join(project, "assets"))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Read the one sidecar rather than every one under assets/.
	item, ok, err := browser.Find(root, filepath.ToSlash(target))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no tracked asset %q", target)
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file: %s", source)
	}
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = browser.ReimportMaterial(ctx, root, item, f, func(step string) {
		fmt.Fprintln(os.Stderr, step, item.Path)
	})
	if err != nil {
		return err
	}
	fmt.Println(item.ID, item.Path)
	return nil
}
