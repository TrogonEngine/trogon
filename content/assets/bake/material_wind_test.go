package bake

import (
	"encoding/json/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestMaterialWind(t *testing.T) {
	var f MaterialFile
	if err := json.Unmarshal([]byte(`{"schema_version": 1, "wind": {"bend": 0.2, "push": 4}}`), &f, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if m, err := f.Material(); err != nil || m.Wind != (gfx.WindBend{Bend: .2, Push: 4}) {
		t.Error("the wind is lost", m, err)
	}
}
