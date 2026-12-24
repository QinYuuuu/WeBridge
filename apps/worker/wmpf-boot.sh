#!/bin/sh
# Root boot helper for Worker containers. It starts the WMPF debugger
# supervisor with only CAP_SYS_PTRACE in its ambient set, then drops to worker
# for the normal WeChat/Xvfb process tree. Never leave a root process behind.
set -eu

# setpriv changes the UID but leaves HOME pointing at /root.
export HOME=/home/worker

# Worker and MCP credentials come from the saved instance environment.
setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs \
	--inh-caps +sys_ptrace --ambient-caps +sys_ptrace \
	/usr/local/bin/webridge-worker wmpf-supervisor &

exec setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs -- "$@"
