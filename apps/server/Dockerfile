FROM golang:1.26.12-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
ENV GOPROXY="https://goproxy.cn|https://proxy.golang.org"
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server/ ./
RUN go build -mod=readonly -trimpath -buildvcs=false -o /out/webridge-server .

# The image builder invokes the local daemon through the Docker CLI and Buildx.
FROM docker:28-cli
WORKDIR /app
COPY --from=build /out/webridge-server /usr/local/bin/webridge-server
COPY apps/worker/ apps/worker/
COPY third_party/WMPFDebugger/ third_party/WMPFDebugger/
COPY third_party/wmpf-mcp-bridge/ third_party/wmpf-mcp-bridge/
EXPOSE 3780
ENTRYPOINT ["/usr/local/bin/webridge-server"]
