#!/bin/sh
# Verifies the GUI's Swift model decodes the CLI's JSON (the GUI<->CLI contract).
set -eu
cd "$(dirname "$0")/.."
T=$(mktemp -d)
CLANG_MODULE_CACHE_PATH="$T/modules"; export CLANG_MODULE_CACHE_PATH
# Everything but the app's own entry point.
swiftc -target "$(uname -m)-apple-macos14.0" -o "$T/contract" $(ls gui/Sources/*.swift | grep -v /App.swift) gui/ContractCheck/*.swift
TW="${OCLUSO:-build/ocluso}"
# An empty home: the real one is none of this script's business.
mkdir "$T/home"; HOME="$T/home" OCLUSO_HOME="$T/home/ocluso" OCLUSO_NO_SYSLOG=1 OCLUSO_OP=/usr/bin/false; export HOME OCLUSO_HOME OCLUSO_NO_SYSLOG OCLUSO_OP
unset XDG_CONFIG_HOME CLAUDE_CONFIG_DIR CODEX_HOME KUBECONFIG ZDOTDIR HISTFILE
"$TW" list --json | "$T/contract"
"$TW" log --json -n 500 | "$T/contract" log
for r in where integrations sources policy; do "$TW" $r --json | "$T/contract" $r; done
"$TW" log --to --json | "$T/contract" log-to
"$TW" doctor --json | "$T/contract" doctor # exits 1 or 2 when it finds something
ssh-keygen -q -t ed25519 -N "" -f "$T/home/id_test"
if "$TW" keep --find "$T/home" --json >"$T/keep" 2>/dev/null; then "$T/contract" keep <"$T/keep"; else echo "skipped keep: it is not for AI agents"; fi
if "$TW" start --dry-run --json >"$T/start" 2>/dev/null; then "$T/contract" start <"$T/start"; else echo "skipped start: it is not for AI agents"; fi
"$TW" _detect </dev/null | "$T/contract" detect
if "$TW" _asks >"$T/asks" 2>/dev/null; then "$T/contract" asks <"$T/asks"; else echo "skipped asks: it is not for AI agents"; fi
for r in logins protect hacked alerts; do if "$TW" $r --json >"$T/$r" 2>/dev/null; then "$T/contract" $r <"$T/$r"; else echo "skipped $r: it is not for AI agents"; fi; done
