package clipreview

import (
	"encoding/json"
	"github.com/trogonengine/trogon/tools/editor/internal/draftreview"
)

func Call(dir string, args map[string]json.RawMessage) (json.RawMessage, error) {
	return draftreview.Call("animation", dir, args)
}
