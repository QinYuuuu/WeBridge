#!/bin/sh
# Root boot helper for debug-enabled containers. It starts the WMPF debugger
# supervisor with only CAP_SYS_PTRACE in its ambient set, then drops to worker
# for the normal WeChat/Xvfb process tree. Never leave a root process behind.
set -eu

# This entrypoint is selected only for debug-enabled containers. The Worker API key
# stays in the read-only config mount; MCP inherits the instance environment.
setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs \
	--inh-caps +sys_ptrace --ambient-caps +sys_ptrace \
	/usr/local/bin/webridge-worker wmpf-supervisor &

exec setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs -- "$@"
