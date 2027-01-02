package standalone

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

func assetCommand(ctx context.Context, out io.Writer, project, from, to, token string) error {
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if from == "" {
		index, err := browser.Inspect(ctx, root)
		if err != nil {
			return err
		}
		return enc.Encode(index)
	}
	from, to = filepath.ToSlash(from), filepath.ToSlash(to)
	if token == "" {
		plan, err := browser.ReviewMove(ctx, root, from, to)
		if err != nil {
			return err
		}
		return enc.Encode(plan)
	}
	if err := browser.ConfirmMove(ctx, root, from, to, token); err != nil {
		return err
	}
	return enc.Encode(struct{ Moved string }{to})
}
