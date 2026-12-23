# Test worker for the instance lifecycle. Does not contain WeChat.
ARG BASE=alpine:3.22
FROM ${BASE}
RUN apk add --no-cache xvfb xauth xdpyinfo \
    && adduser -D -u 10001 worker \
    && mkdir /profile && chown worker:worker /profile
USER worker
ENV DISPLAY=:99 XAUTHORITY=/tmp/.Xauthority
HEALTHCHECK --interval=2s --timeout=2s --retries=5 CMD xdpyinfo >/dev/null && test -w /profile
CMD ["sh", "-ec", "umask 077; touch \"$XAUTHORITY\"; xauth add \"$DISPLAY\" . $(od -An -N16 -tx1 /dev/urandom | tr -d ' '); exec Xvfb \"$DISPLAY\" -screen 0 1280x720x24 -nolisten tcp -auth \"$XAUTHORITY\""]
