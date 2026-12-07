#!/bin/sh
# Verifies the GUI's Swift model decodes the CLI's JSON (the GUI<->CLI contract).
set -eu
cd "$(dirname "$0")/.."
T=$(mktemp -d)
swiftc -o "$T/contract" gui/Sources/Model.swift gui/Sources/CLI.swift gui/ContractCheck/main.swift
TW="${TOKENWARD:-build/tokenward}"
"$TW" list --json | "$T/contract"
"$TW" log --json -n 500 | "$T/contract" log
