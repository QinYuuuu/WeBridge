#!/bin/sh
# Root boot helper for Worker containers. It starts the WMPF debugger
# supervisor with only CAP_SYS_PTRACE in its ambient set, then drops to worker
# for the normal WeChat/Xvfb process tree. Never leave a root process behind.
set -eu

# setpriv changes the UID but leaves HOME pointing at /root.
export HOME=/home/worker

if [ -n "${WEBRIDGE_PROXY_URL:-}" ]; then
	invalid_proxy() {
		echo "Invalid WEBRIDGE_PROXY_URL, expected http://host:port or socks5://host:port" >&2
		exit 1
	}
	case "$WEBRIDGE_PROXY_URL" in
		http://*) kind=http-connect ;;
		socks5://*) kind=socks5 ;;
		*) invalid_proxy ;;
	esac
	address=${WEBRIDGE_PROXY_URL#*://}
	host=${address%:*}
	port=${address##*:}
	case "$host" in ''|-*|*[!a-zA-Z0-9_.-]*) invalid_proxy ;; esac
	case "$port" in ''|0*|*[!0-9]*) invalid_proxy ;; esac
	[ "$address" = "$host:$port" ] && [ "$port" -le 65535 ] || invalid_proxy

	# Redirect new IPv4 TCP connections before starting any Worker process.
	# Exempt the proxy's own UID, not its destination, to prevent direct access.
	iptables -t nat -I OUTPUT -p tcp ! -d 127.0.0.0/8 -m owner ! --uid-owner redsocks -j REDIRECT --to-ports 12345
	# The output interface can still be eth0 here. Check the translated IP.
	iptables -I OUTPUT ! -d 127.0.0.0/8 -p tcp --syn -m owner ! --uid-owner redsocks -j REJECT
	if grep -q . /proc/net/if_inet6; then
		ip6tables -I OUTPUT ! -o lo -p tcp --syn -j REJECT
	fi
	unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
	/usr/sbin/redsocks -c /dev/stdin <<EOF
base {
	log_info = off;
	log = stderr;
	daemon = on;
	user = redsocks;
	group = redsocks;
	redirector = iptables;
}
redsocks {
	local_ip = 127.0.0.1;
	local_port = 12345;
	ip = $host;
	port = $port;
	type = $kind;
}
EOF
fi

# Worker and MCP credentials come from the saved instance environment.
setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs \
	--inh-caps +sys_ptrace --ambient-caps +sys_ptrace \
	/usr/local/bin/webridge-worker wmpf-supervisor &

exec setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs -- "$@"
