#!/bin/sh
set -eu

CDPATH= cd -- "$(dirname -- "$0")"

if [ "$#" -eq 0 ]; then
	if ! command -v go >/dev/null 2>&1; then
		echo 'Install Go or run ./start.sh --use-binary with a compiled WeBridge server.' >&2
		exit 1
	fi
	exec go run ./apps/server
fi

if [ "$#" -eq 1 ] && [ "$1" = "--use-binary" ]; then
	if [ ! -f ./webridge-server ] || [ ! -x ./webridge-server ]; then
		echo 'Missing or non-executable ./webridge-server. Build it with: go build -o webridge-server ./apps/server' >&2
		exit 1
	fi
	exec ./webridge-server
fi

echo 'Usage: ./start.sh [--use-binary]' >&2
exit 2
