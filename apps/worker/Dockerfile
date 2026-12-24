FROM public.ecr.aws/docker/library/debian:bookworm-slim

# The upstream package only declares its font dependency.
RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates curl dbus-daemon fonts-noto-cjk tini \
        xauth x11-utils xvfb libxdamage1 libxrandr2 libjpeg62-turbo \
        libasound2 libatomic1 libegl1 libgbm1 libgl1 libgtk-3-0 libnss3 \
        libpulse0 libsecret-1-0 libxkbcommon-x11-0 libxss1 libxtst6 \
        libxcb-cursor0 libxcb-icccm4 libxcb-image0 libxcb-keysyms1 \
        libxcb-randr0 libxcb-render-util0 libxcb-shape0 libxcb-xinerama0 \
    && cd /tmp && apt-get download tigervnc-scraping-server \
    && dpkg-deb -x tigervnc-scraping-server_*.deb /tmp/tiger \
    && install -m 755 tiger/usr/bin/X0tigervnc /usr/bin/X0tigervnc \
    && install -D -m 644 tiger/usr/share/doc/tigervnc-scraping-server/copyright /usr/share/doc/tigervnc-scraping-server/copyright \
    && X0tigervnc -version \
    && rm -rf /tmp/tiger /tmp/tigervnc-scraping-server_*.deb /var/lib/apt/lists/*

# WeChat 4.1.13.29 for Linux x86_64. Tencent updates the file at this URL.
ARG WECHAT_SHA256=d5b21c6e21186a58b2c2fd41712a4ef90f9452735931a6b8500e85c5b0913b0b
RUN curl -fsSL --retry 3 -o /tmp/wechat.deb \
        https://dldir1v6.qq.com/weixin/Universal/Linux/WeChatLinux_x86_64.deb \
    && echo "$WECHAT_SHA256  /tmp/wechat.deb" | sha256sum -c - \
    && dpkg -i /tmp/wechat.deb && rm /tmp/wechat.deb \
    && test -x /usr/bin/wechat

RUN useradd --create-home --uid 10001 worker
USER worker
WORKDIR /home/worker
ENV DISPLAY=:99 XAUTHORITY=/home/worker/.Xauthority LANG=C.UTF-8

# The host compiles the Worker and sends only the binary as build context.
ENV WEBRIDGE_WORKER_PORT=23100
LABEL webridge.worker.port=${WEBRIDGE_WORKER_PORT}
COPY --chmod=0755 webridge-worker /usr/local/bin/webridge-worker
HEALTHCHECK --interval=2s --timeout=2s --retries=5 CMD curl --noproxy '*' -fsS --max-time 1 "http://127.0.0.1:$WEBRIDGE_WORKER_PORT/health" >/dev/null
# A previous shutdown can leave the private display's PID lock behind.
CMD ["tini", "-g", "--", "sh", "-ec", "umask 077; rm -f /tmp/.X99-lock; touch \"$XAUTHORITY\"; exec xvfb-run -f \"$XAUTHORITY\" -s '-screen 0 1280x720x24 -nolisten tcp' dbus-run-session -- /usr/local/bin/webridge-worker"]
