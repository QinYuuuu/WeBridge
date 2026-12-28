#!/bin/sh
# Use the Bookworm image's suites and signing keys for every mirror. The slim
# images do not have a CA bundle until this step installs ca-certificates.
set -eu

download=
if [ "$1" = "--download" ]; then
    download=$2
    shift 2
fi

sources=/tmp/webridge.sources
trap 'rm -f "$sources"' EXIT

apt() {
    # Keep archives outside the path cleared by Debian's docker-clean hook.
    apt-get -o Dir::Etc::sourcelist="$sources" -o Dir::Etc::sourceparts=- \
        -o Dir::Cache::archives=/var/cache/webridge-apt \
        -o Acquire::Retries=1 -o Acquire::http::Timeout=15 "$@"
}

fetch() {
    apt update --error-on=any &&
        apt install -y --no-install-recommends --download-only "$@" &&
        { [ -z "$download" ] || (cd /tmp && apt download "$download"); }
}

for host in $DEBIAN_MIRRORS deb.debian.org; do
    echo "Debian packages from $host"
    sed "s|http://deb.debian.org/|http://$host/|g" /etc/apt/sources.list.d/debian.sources > "$sources"
    if fetch "$@"; then
        # Never retry a partially executed package installation on a new mirror.
        apt install -y --no-install-recommends --no-download "$@"
        exit 0
    fi
    echo "Could not fetch Debian packages from $host" >&2
done
exit 1
