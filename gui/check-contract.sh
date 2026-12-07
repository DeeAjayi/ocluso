#!/bin/sh
# Verifies the GUI's Swift model decodes the CLI's JSON (the GUI<->CLI contract).
set -eu
cd "$(dirname "$0")/.."
T=$(mktemp -d)
# Everything but the app's own entry point.
swiftc -target "$(uname -m)-apple-macos14.0" -o "$T/contract" $(ls gui/Sources/*.swift | grep -v /App.swift) gui/ContractCheck/*.swift
TW="${OCLUSO:-build/ocluso}"
"$TW" list --json | "$T/contract"
"$TW" log --json -n 500 | "$T/contract" log
for r in where integrations sources; do "$TW" $r --json | "$T/contract" $r; done
"$TW" doctor --json | "$T/contract" doctor # exits 1 or 2 when it finds something
if "$TW" start --dry-run --json >"$T/start" 2>/dev/null; then "$T/contract" start <"$T/start"; else echo "skipped start: it is not for AI agents"; fi
"$TW" _detect </dev/null | "$T/contract" detect
