#!/bin/sh
# A stand-in for ocluso, for the tests. It records how it was called in $FAKE_DIR and answers like the real one.
# FAKE_MODE: slow (never answers), fail (an error that repeats the value, as a bad program might), rejected.
set -u
dir="${FAKE_DIR:?}"
n=$(ls "$dir" 2>/dev/null | grep -c '^call-')
call="$dir/call-$n"
mkdir -p "$call"
for a in "$@"; do printf '%s\n' "$a"; done >"$call/args"
env | grep -E '^(CLAUDECODE|OCLUSO_AGENT|CODEX_CI|SHLVL|PATH|PWD)=' >"$call/env"
cat >"$call/stdin"
case "${FAKE_MODE:-}" in
slow) sleep 30 ;;
fail)
	printf 'ocluso: that went wrong with %s in it\n' "$(cat "$call/stdin")" >&2
	exit 1
	;;
esac
case "$1" in
version) echo "ocluso ${FAKE_VERSION:-0.10.0}" ;;
list)
	cat <<'EOF'
{"tokens":[{"name":"GITHUB_TOKEN","provider":"github","health":{"level":0,"status":"ok"},"last_check":{"status":"valid"}}],"worst":"ok","agent_context":false,"removed_keys":[]}
EOF
	;;
providers) echo '{"providers":[{"name":"github","label":"GitHub","page":"https://github.com/settings/tokens"}]}' ;;
check)
	if [ "${FAKE_MODE:-}" = rejected ]; then
		echo '{"results":[{"name":"'"$2"'","result":{"status":"invalid","message":"HTTP 401: Bad credentials"}}],"worst":"critical"}'
		exit 2
	fi
	echo '{"results":[{"name":"'"$2"'","result":{"status":"valid","message":"works","identity":"octo"}}],"worst":"ok"}'
	;;
add) echo "Stored $2 in this Mac's keychain." ;;
rotate) echo "Rotated $2 at 2026-12-09 10:00." ;;
*)
	echo "ocluso: unknown command" >&2
	exit 64
	;;
esac
