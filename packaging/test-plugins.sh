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
cat > "$tmp/fixture.py" <<'PY'
import json, pathlib, zipfile
for name in ('mixer', 'diagnostics', 'effects', 'text'):
    path = 'github.com/trogonengine/' + name
    root = pathlib.Path('../proxy', path, '@v')
    root.mkdir(parents=True)
    versions = ['v0.1.0-alpha.1', 'v0.2.0', 'v1.0.0']
    if name == 'effects':
        versions += ['v0.1.0-alpha.2', 'v0.1.0-alpha.10', 'v0.1.0-beta.1']
    (root / 'list').write_text('\n'.join(versions)+'\n')
    for version in versions:
        data = 'module '+path+'\n\ngo 1.27\n'
        (root / (version+'.info')).write_text(json.dumps(dict(Version=version, Time='2026-01-01T00:00:00Z')))
        (root / (version+'.mod')).write_text(data)
        with zipfile.ZipFile(root / (version+'.zip'), 'w') as archive:
            archive.writestr(path+'@'+version+'/go.mod', data)
            archive.writestr(path+'@'+version+'/plugin.go', 'package '+name+'\n')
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
for n in mixer text diagnostics; do
  test "$(go list -m -f '{{.Version}}' github.com/trogonengine/$n)" = v0.1.0-alpha.1
done
go build ./...
commit updated
bash packaging/plugins.sh update
git diff --exit-code HEAD -- go.mod go.sum
echo '// local edit' >>go.mod
if bash packaging/plugins.sh update; then exit 1; fi
grep -Fq '// local edit' go.mod
