FROM alpine:3.25
WORKDIR /app
ENV NODE_ENV=production MCP_HOST=0.0.0.0
RUN apk upgrade --no-cache \
    && apk add --no-cache nodejs \
    && addgroup -g 1000 node \
    && adduser -D -u 1000 -G node node \
    && mkdir reports && chown node:node reports
COPY package.json package-lock.json ./
RUN apk add --no-cache npm \
    && npm ci --omit=dev --no-audit --no-fund \
    && npm cache clean --force \
    && apk del npm
COPY LICENSE ./
COPY rules ./rules
COPY third_party ./third_party
COPY dist ./dist
USER node
EXPOSE 43827
CMD ["node", "dist/index.js"]
