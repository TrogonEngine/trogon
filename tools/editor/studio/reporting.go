package studio

import (
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/diagnostics"
)

func (e *studio) reportSettings() {
	path := filepath.Join(e.root, "crash-report.txt")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		e.fail(err)
		return
	}
	s := &sheet{name: "report", title: "Desktop crash reports", note: "Leave blank to turn off. Players review a summary before sharing.", ask: "GitHub owner/repository or HTTPS endpoint", text: string(b), done: "Save"}
	s.enter = func(text string) error {
		if err := diagnostics.ReportTarget(text).Validate(); err != nil {
			return err
		}
		if err := core.WriteFileAtomic(path, []byte(text)); err != nil {
			return err
		}
		e.closeSheet()
		e.status = "Saved crash reporting settings"
		return nil
	}
	e.showSheet(s)
}
