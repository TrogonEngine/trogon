// Command god3lint runs the engine's analyzers: simlint, hotlint,
// statelint, scopelint, tasklint and quarantinelint. Run it through go vet from the engine module's root:
//
//	go build -o /tmp/god3lint ./cmd/god3lint   # in tools/lint
//	go vet -vettool=/tmp/god3lint ./...        # in the engine or game module
//
// or directly, as god3lint ./... . See the analyzer packages for the rules.
package main

import (
	"github.com/trogonengine/trogon/tools/lint/hotlint"
	"github.com/trogonengine/trogon/tools/lint/quarantinelint"
	"github.com/trogonengine/trogon/tools/lint/scopelint"
	"github.com/trogonengine/trogon/tools/lint/simlint"
	"github.com/trogonengine/trogon/tools/lint/statelint"
	"github.com/trogonengine/trogon/tools/lint/tasklint"
	"golang.org/x/tools/go/analysis/multichecker"
)

func main() {
	multichecker.Main(simlint.Analyzer, hotlint.Analyzer, statelint.Analyzer, scopelint.Analyzer, tasklint.Analyzer,
		quarantinelint.Analyzer)
}
