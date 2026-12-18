#!/usr/bin/env bash
# Runs guardcheck over the commits a pull request proposes or a push
# adds (docs/agent-guards.md). guardcheck is built from trogon's main
# branch, never from the revision under test, so a branch cannot weaken
# the check it is checked by.
#
# Environment: EVENT (pull_request, push or other), BASE and HEAD for a
# pull request, BEFORE and AFTER for a push. GUARDCHECK names a prebuilt
# binary and skips the build (for tests). The working directory is the
# checked-out repository, with its full history.
set -euo pipefail

case ${EVENT:-} in
pull_request)
	range="$BASE..$HEAD"
	;;
push)
	if [[ -z ${BEFORE:-} || $BEFORE =~ ^0+$ ]]; then
		echo "guard: a new branch has no previous commit; nothing to check"
		exit 0
	fi
	range="$BEFORE..$AFTER"
	;;
*)
	echo "guard: nothing to check on ${EVENT:-no event}"
	exit 0
	;;
esac

bin=${GUARDCHECK:-}
if [[ -z $bin ]]; then
	tmp=${RUNNER_TEMP:-$(mktemp -d)}
	src="$tmp/guardcheck-src"
	rm -rf "$src"
	git clone --quiet --depth 1 --filter=blob:none --sparse https://github.com/TrogonEngine/trogon.git "$src"
	git -C "$src" sparse-checkout set tools/guardcheck
	bin="$tmp/guardcheck"
	(cd "$src" && GOWORK=off CGO_ENABLED=0 go build -o "$bin" ./tools/guardcheck)
	echo "guard: guardcheck from trogon main $(git -C "$src" rev-parse --short HEAD)"
fi
"$bin" "$range"
