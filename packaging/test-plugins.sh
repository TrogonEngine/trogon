#!/usr/bin/env bash
# Exercise the full updater offline with synthetic modules and an isolated cache.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/sdk/packaging" "$tmp/sdk/tools/lint/cmd"
cp packaging/plugins.sh "$tmp/sdk/packaging/"
cp tools/lint/go.{mod,sum} "$tmp/sdk/tools/lint/"
cp -r tools/lint/cmd/pluginversions "$tmp/sdk/tools/lint/cmd/"
export GOWORK=off GOTOOLCHAIN=local
(cd tools/lint && go build -o "$tmp/check" ./cmd/pluginversions)
export GOPROXY="file://$tmp/proxy,file://$(go env GOMODCACHE)/cache/download"
export GOFLAGS=-modcacherw GOMODCACHE="$tmp/cache" GONOPROXY=none GOSUMDB=off
cd "$tmp/sdk"
git init -q -b main
printf 'v0.1.0-alpha.1\n' > VERSION
printf 'module github.com/trogonengine/trogon\n\ngo 1.27\n\ntoolchain go1.27.1\n' >go.mod
echo "package trogon" > use.go
# The architecture probe runs go list against each candidate. A release may
# compile and still introduce a forbidden import. Keep the rule in a sibling
# file to exercise the shared helpers used by the SDK architecture tests.
echo 'package trogon_test' > arch_modules_test.go
echo 'package trogon_test' > arch_deps_test.go
cat > arch_headless_test.go <<'GO'
package trogon_test

const forbiddenImport = "unsafe"
GO
cat > arch_test.go <<'GO'
package trogon_test

import (
    "os/exec"
    "strings"
    "testing"
)

func TestArchitecture(t *testing.T) {
    out, err := exec.Command("go", "list", "-f", "{{.Imports}}", "github.com/trogonengine/animation").CombinedOutput()
    if err != nil || strings.Contains(string(out), forbiddenImport) {
        t.Fatalf("unexpected animation imports %s (%v)", out, err)
    }
}
GO
cat > "$tmp/fixture.py" <<'PY'
import json, pathlib, sys, zipfile

def publish(name, version, code="", requirement=""):
    path = 'github.com/trogonengine/' + name
    root = pathlib.Path('../proxy', path, '@v')
    root.mkdir(parents=True, exist_ok=True)
    with (root / 'list').open('a') as out:
        out.write(version + '\n')
    data = 'module '+path+'\n\ngo 1.27\n'+requirement
    (root / (version+'.info')).write_text(json.dumps(dict(Version=version, Time='2026-01-02T00:00:00Z')))
    (root / (version+'.mod')).write_text(data)
    with zipfile.ZipFile(root / (version+'.zip'), 'w') as archive:
        archive.writestr(path+'@'+version+'/go.mod', data)
        archive.writestr(path+'@'+version+'/plugin.go', 'package '+name+'\n'+code)

if sys.argv[1:] == ['mixed']:
    publish('animation', 'v0.1.0-alpha.2', 'import _ "unsafe"\n')
    publish('diagnostics', 'v0.1.0-alpha.2')
    publish('effects', 'v0.1.0-alpha.11', 'var _ = missingAPI\n')
    publish('mixer', 'v0.1.0-alpha.2')
    publish('extra', 'v0.1.0')
    publish('text', 'v0.1.0-alpha.2', 'import _ "github.com/trogonengine/extra"\n',
            'require github.com/trogonengine/extra v0.1.0\n')
    sys.exit()

for name in ('animation', 'mixer', 'diagnostics', 'effects', 'text'):
    path = 'github.com/trogonengine/' + name
    versions = ['v0.1.0-alpha.1', 'v0.2.0', 'v1.0.0']
    if name == 'effects':
        versions += ['v0.1.0-alpha.2', 'v0.1.0-alpha.10', 'v0.1.0-beta.1']
    for version in versions:
        publish(name, version)
    with open('go.mod','a') as mod, open('use.go','a') as code:
        mod.write('require '+path+' v0.1.0-alpha.1\n')
        code.write('import _ "'+path+'"\n')
PY
python3 "$tmp/fixture.py"
go mod tidy
commit() { git add go.mod go.sum; git -c user.name=Test -c user.email=test@example.invalid commit -qm "$1"; }
commit fixture
bash packaging/plugins.sh update
test "$(go list -m -f '{{.Version}}' github.com/trogonengine/effects)" = v0.1.0-alpha.10
for n in animation mixer text diagnostics; do
  test "$(go list -m -f '{{.Version}}' github.com/trogonengine/$n)" = v0.1.0-alpha.1
done
go build ./...
commit updated
bash packaging/plugins.sh update
git diff --exit-code HEAD -- go.mod go.sum

# A mixed set must advance the buildable modules, keep the other pins and
# preserve their checksums. The last successful trial precedes a rejected one.
python3 "$tmp/fixture.py" mixed
bash packaging/plugins.sh update
for n in diagnostics mixer; do
  test "$(go list -m -f '{{.Version}}' github.com/trogonengine/$n)" = v0.1.0-alpha.2
done
test "$(go list -m -f '{{.Version}}' github.com/trogonengine/effects)" = v0.1.0-alpha.10
test "$(go list -m -f '{{.Version}}' github.com/trogonengine/text)" = v0.1.0-alpha.1
test "$(go list -m -f '{{.Version}}' github.com/trogonengine/animation)" = v0.1.0-alpha.1
if grep -Eq '/animation v0.1.0-alpha.2|/extra |/effects v0.1.0-alpha.11|/text v0.1.0-alpha.2' go.mod go.sum; then
  echo "rejected module or checksum leaked into the result" >&2
  exit 1
fi
go build -mod=readonly ./...
commit partial
bash packaging/plugins.sh update
git diff --exit-code HEAD -- go.mod go.sum

echo '// local edit' >>go.mod
if bash packaging/plugins.sh update; then exit 1; fi
grep -Fq '// local edit' go.mod
