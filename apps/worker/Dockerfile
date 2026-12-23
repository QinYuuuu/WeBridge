# The host compiles the Worker and sends only the binary as build context.
FROM localhost/webridge/wechat:runtime
ARG WORKER_PORT
ENV WEBRIDGE_WORKER_PORT=${WORKER_PORT}
LABEL webridge.worker.port=${WORKER_PORT}
COPY --chmod=0755 webridge-worker /usr/local/bin/webridge-worker
HEALTHCHECK --interval=2s --timeout=2s --retries=5 CMD curl --noproxy '*' -fsS --max-time 1 "http://127.0.0.1:$WEBRIDGE_WORKER_PORT/health" >/dev/null
# A previous shutdown can leave the private display's PID lock behind.
CMD ["tini", "-g", "--", "sh", "-ec", "umask 077; rm -f /tmp/.X99-lock; touch \"$XAUTHORITY\"; exec xvfb-run -f \"$XAUTHORITY\" -s '-screen 0 1280x720x24 -nolisten tcp' dbus-run-session -- /usr/local/bin/webridge-worker"]
