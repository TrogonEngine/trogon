package exacttest

import (
	"strings"
	"testing"
)

func TestScan(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles for another processor")
	}
	found, err := scan([]string{"./testdata/bits"})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(found, "\n")
	for _, want := range []string{"bits.BadSum fuses", "bits.BadInlined fuses", "bits.BadMath calls math.", "bits.BadVector calls", "bits.BadDeep calls"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "bits.Good") {
		t.Errorf("a good function is blamed:\n%s", all)
	}
	if _, err := scan([]string{"./nowhere"}); err == nil {
		t.Error("a missing package is fine")
	}
	if _, err := read(nil); err == nil {
		t.Error("an empty listing is fine")
	}
}

func TestExceptions(t *testing.T) {
	Check(t, []string{"./testdata/bits"}, "github.com/trogonengine/trogon/foundation/core/exact/exacttest/testdata/bits.Bad")
}
