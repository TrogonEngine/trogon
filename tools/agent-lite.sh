#!/usr/bin/env bash
# Launch a private step-only agent API and bridge MCP over stdin/stdout.
set -euo pipefail
case "${1:-0}" in
    0) tags=agentapi,nullbackend; scopes='"read","sim"'; mode=(-agent-lite) ;;
    [1-5]) tags=agentapi; scopes='"read","sim","capture"'; mode=(-agent-fps "$1" -backend software) ;;
    *) echo 'usage: agent-lite.sh [0-5 frames per second]' >&2; exit 2 ;;
esac
cd "$(dirname "$0")/.."
umask 077
dir=$(mktemp -d "${TMPDIR:-/tmp}/trogon-agent.XXXXXXXX")
host=
bridge=
cleanup() {
    trap - EXIT INT TERM HUP
    for pid in "$bridge" "$host"; do
        if [[ -n "$pid" ]]; then
            kill "$pid" 2>/dev/null || true
            wait "$pid" 2>/dev/null || true
        fi
    done
    rm -f -- "$dir"/{host,bridge,agent.sock,tokens.json}
    rmdir -- "$dir"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
export CGO_ENABLED=0
export GOMAXPROCS="${GOMAXPROCS:-2}"
go build -buildvcs=false -mod=readonly -tags "$tags" -o "$dir/host" ./cmd/headless
go build -buildvcs=false -mod=readonly -o "$dir/bridge" github.com/trogonengine/agents/cmd/mcp-bridge

# Share a private token file. The token never appears in a process argument.
token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
printf '{"tokens":[{"agent_id":"local","token":"%s","scopes":[%s]}]}\n' "$token" "$scopes" > "$dir/tokens.json"
unset token
export GOMEMLIMIT="${GOMEMLIMIT:-96MiB}"
"$dir/host" "${mode[@]}" -agent-socket "$dir/agent.sock" -token-file "$dir/tokens.json" </dev/null >&2 &
host=$!
for ((i=0;i<500;i++)); do
    [[ -S "$dir/agent.sock" ]] && break
    kill -0 "$host" 2>/dev/null || { echo 'Agent host stopped during startup' >&2; exit 1; }
    sleep .02
done
[[ -S "$dir/agent.sock" ]] || { echo 'Agent socket timed out' >&2; exit 1; }
"$dir/bridge" -socket "$dir/agent.sock" -agent local -token-file "$dir/tokens.json" <&0 &
bridge=$!
# A closed client or an unexpected host exit must also stop its sibling.
wait -n -p ended "$host" "$bridge" || status=$?
if [[ "$ended" == "$host" ]]; then
    host=
    exit 1
fi
bridge=
exit "${status:-0}"
