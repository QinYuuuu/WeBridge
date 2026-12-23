# WeBridge · Go 控制中心

[English](README.md) | **简体中文**

用浏览器创建、查看、启动和停止实例。每个运行实例使用独立的 Linux 容器和持久卷。当前[测试镜像](apps/worker/Dockerfile)只运行 Xvfb，健康检查验证显示可用、卷可写。**尚未接入微信登录和画面预览。** 原 Windows Node 服务和 `/local/*` 路由已移除。

## 启动

使用 [go.mod](go.mod) 指定的 Go 工具链。在仓库根目录按操作系统选择一组命令。Windows 默认直接调用 [WSL 自带的 `wslc.exe`](https://learn.microsoft.com/zh-cn/windows/wsl/wsl-container)，Ubuntu 默认调用 `docker`。两种后端各自保存镜像、容器和卷。

**Ubuntu / Docker**

```sh
docker build -t webridge/xvfb-test:local apps/worker
go run ./apps/server
```

**Windows / 原生 WSLC**

```powershell
wslc build -t webridge/xvfb-test:local apps/worker
go run ./apps/server -runtime wslc
```

如果构建时无法拉取基础镜像，可在有该镜像的开发机运行 `docker save -o xvfb-test.tar webridge/xvfb-test:local`，将文件复制到 Windows 后运行 `wslc load --input xvfb-test.tar`。用 `wslc image ls` 确认标签，再启动服务。

打开[实例管理页](http://127.0.0.1:3780)。服务仅监听本机回环地址，**没有登录、权限控制或用户隔离**。能访问端口的程序都可以管理全部实例，请勿对外转发。可用环境变量 `PORT` 修改端口。

- 新实例默认停止。启动后，显示健康检查通过才进入 `RUNNING`。微信登录状态始终为 `UNKNOWN`。
- 停止会移除容器并保留卷。再次启动会挂载同一卷。退出控制中心不会停止容器。
- 默认数据库为 `.webridge/instances-wslc.db` 或 `.webridge/instances-docker.db`。可用 `-runtime wslc` 或 `-runtime docker` 指定后端，用 `-db` 指定数据库路径。每套数据使用一个控制中心进程和同一个容器后端。启动时会核对实例记录、容器标签和卷，恢复未完成的启停请求。

## 接口

| 请求 | 行为 |
| --- | --- |
| `POST /v1/instances` | 提交 `{"name":"测试实例"}` 或 `{}`，返回 201 和实例信息。名称最长 64 个字符 |
| `GET /v1/instances` | 返回 `runtime` 和 `items` |
| `GET /v1/instances/{id}` | 返回期望状态、实际状态、卷引用、运行代次和最近错误 |
| `POST /v1/instances/{id}/start`、`POST /v1/instances/{id}/stop` | 提交 `{}`，返回 202、操作记录和查询地址 `Location` |
| `GET /v1/operations/{id}` | 查询 `QUEUED`、`RUNNING`、`SUCCEEDED`、`FAILED` 或 `UNKNOWN_EFFECT` |

POST 需要 `Content-Type: application/json` 和 16–200 字节的 `Idempotency-Key`。同一实例同一动作使用同一个键可查询原操作。创建时重复使用同一键但更改名称，或在已有操作执行时提交新操作，返回 409。结果不确定时先查看实例状态。

## 开发

[路由](apps/server/api/router/) → [HTTP 处理](apps/server/api/handler/) → [业务组件](apps/server/component/) → [数据库](apps/server/builder/store/database/) 和 [容器接口](apps/server/builder/container/)。[Web](apps/web/) 编译进 Go 程序。新增后端需实现 `container.Runtime` 的 `Inspect`、`Start`、`Stop`。

```sh
go test ./...
go vet ./...
# 修改 Runtime 接口后重新生成测试替身
go run github.com/vektra/mockery/v2@v2.53.8
# 在已构建测试镜像的 Linux 主机上运行双实例测试
WEBRIDGE_DOCKER_TEST=1 go test -count=1 -v ./apps/server/builder/container
```

Windows 在 PowerShell 中设置 `$env:WEBRIDGE_WSLC_TEST='1'` 后，运行 `go test -count=1 -v ./apps/server/builder/container` 验证原生 WSLC。两套测试均需提前准备对应镜像，会清理自己创建的容器与卷。

Node.js 22.13+ 仅用于开发工具。运行 `npm ci` 后，`npm run check` 检查类型和 Go 代码，`npm test` 运行 Go 测试和历史会话回归，`npm run test:web` 使用 Edge 或 `CHROME_PATH` 指定的浏览器验证控制台，`npm run validate` 校验[早期会话契约](packages/contracts/openapi.yaml)。这些会话路由只存在于测试中。后续计划见[架构设计](docs/architecture.md)。
