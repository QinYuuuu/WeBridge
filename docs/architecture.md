# WeBridge 平台架构

**目标架构草案 v0.2 · 2026-12-23**　当前[运行版本](../README.zh-CN.md)实现了单机实例管理、微信登录状态识别、窗口只读预览和人工接管。Go 服务没有平台用户鉴权，使用预装 Linux 微信和 Xvfb 的容器。身份、授权和自动化属于后续设计。

WeBridge 用一个控制中心管理多个微信实例。**每个运行中的实例独占一个 Linux 容器和一套虚拟显示。** 用户在 Web 里选择实例，浏览器所在的电脑无需安装微信。停止后保留容器和微信数据，删除实例时一并清理。

## 1. 当前能力与目标

| 范围 | 当前仓库 | 下一阶段 |
| --- | --- | --- |
| 服务 | [Go 控制中心](../apps/server/main.go) 通过宿主机 `127.0.0.1` 提供入口，使用 SQLite 持久化实例和操作 | 接入 Worker 心跳和能力报告 |
| Web | [实例控制台](../apps/server/web/) 支持创建、查看、启停、详情和限时预览 | 验证扫码及手机确认后的窗口切换 |
| 执行环境 | [WSLC 后端](../apps/server/builder/container/wslc.go)启动[预装微信和 Go Worker 的容器](../apps/worker/Dockerfile)，微信数据随容器删除 | 验证重建后环境隔离 |
| 登录与预览 | `RUNNING` 表示进程和显示健康。[Worker](wechat-launch.zh-CN.md#worker-http) 根据微信窗口属性推断登录状态。开启预览后，控制中心识别 PNG 中可见的登录码并转发画面 | 验证首次登录、重建后重新登录和双实例隔离 |
| 自动化 | [模拟会话路由](../tests/integration/session-routes.ts) 仅供回归测试 | 先验证 Linux 能力，随后接入受限任务和 MCP |

[Docker Compose](../compose.yaml) 支持 `internal` 模式。

## 2. 组件与部署

```mermaid
flowchart TB
    Web["Web 控制台"] -->|HTTPS| Platform
    API["业务 API 客户端"] -->|HTTPS| Platform
    Agent["AI Agent"] --> MCP["MCP 入口 · 后续"]
    MCP -->|受限业务请求| Platform
    subgraph Host["首期部署 · 一台 Linux 主机"]
      Platform["Go 控制中心"] --> DB[("SQLite 实例元数据")]
      Platform --> Scheduler["容器调度模块"]
      Scheduler --> Engine["Docker Engine"]
      Engine -->|创建与停止| A
      Engine -->|创建与停止| B
      subgraph A["实例 A · 容器"]
        WA["Worker A"] --> XA["Xvfb A + Linux 微信 A"]
      end
      subgraph B["实例 B · 容器"]
        WB["Worker B"] --> XB["Xvfb B + Linux 微信 B"]
      end
      WA <-->|私有通道| Platform
      WB <-->|私有通道| Platform
    end
```

**控制中心**持有实例所有权、期望状态、操作记录和当前 Worker 绑定。Web、REST 和 MCP 共享同一套业务逻辑与授权。MCP 只把已经验证且明确授权的业务操作提供给 Agent。首期关闭 MCP 也能完成创建、登录、预览和停止。

**容器调度模块**只接受平台生成的实例规格，使用固定镜像、私有网络和资源上限。仅调度端可访问 容器管理接口。浏览器和 Worker 均无权指定镜像、宿主机路径、任意命令或 运行时参数。首期作为 Go 平台内部模块部署。

**Worker**只负责本实例，管理显示会话、客户端进程、窗口识别和画面采集。Worker 主动连接平台，按实例凭据注册，报告心跳、运行代次和能力。平台通过这条通道发送命令，Worker 返回状态和按需请求的画面。PID、窗口句柄和显示号留在容器内部。

**Web**负责用户确认、预览和操作反馈。页面关闭即结束当前页面的预览，微信是否继续运行由实例的期望状态决定。浏览器不直接连接 Worker、X11 或调试端口。

## 3. 实例标识与数据归属

| 标识 | 生命周期与用途 |
| --- | --- |
| `instance_id` | 平台生成的稳定业务标识。普通重启、容器重建时保持不变，每次访问都校验归属 |
| `worker_boot_id` | 每次 Worker 启动重新生成。替换绑定时废弃旧连接、待处理预览请求和旧目标 |
| `session_generation` | 微信进程替换、账号变更或身份失去可信依据时递增。重新核对账号后才允许恢复账号相关任务 |
| `operation_id` | 对应一次启动、停止或业务操作。客户端用幂等键查询同一次请求的结果 |

控制中心数据库保存实例所有者、期望状态、最近心跳和脱敏审计记录。微信客户端数据仅保存在容器内，随容器删除。二维码和预览帧只在授权请求的传输期间保留，不写入日志、事件流、审计库或 MCP 结果。

实例状态、微信登录状态和预览状态分别记录。例如容器已就绪时，微信仍可能等待手机确认，用户也可以在保持微信运行的同时关闭预览。

## 4. 从创建到恢复

1. **创建实例**。平台从登录身份确定所有者，分配 `instance_id`，初始期望状态为 `STOPPED`。创建操作不触发微信登录。
2. **启动实例**。平台核验已有容器的身份，使用 `wslc start` 启动已停止的容器。容器不存在时才按镜像模板创建。Worker 确认私有显示可用、微信进程存活且能识别目标窗口后上报就绪。仅创建了容器时仍显示“启动中”。
3. **登录与预览**。用户主动打开预览。首次登录时展示本实例的真实微信登录窗口，由用户扫码并在手机确认。已有账号时，只有 Worker 报告支持直接登录且用户明确点击，才请求微信继续登录。允许连续预览至主窗口，页面提前提示可能显示聊天内容。
4. **重新绑定窗口**。登录切换窗口时丢弃旧帧，按叠放顺序合成当前客户端及已核实的微信子进程窗口。无法确定归属的窗口不参与合成。进程或 Worker 更换后撤销旧预览授权，拒绝延迟到达的旧帧。
5. **停止与恢复**。停止实例会关闭预览、撤销运行绑定，执行 `wslc stop`。容器和微信数据保留。再次启动后运行代次更新，旧预览失效。
6. **删除实例**。实例进入 `DELETING`，关闭预览和接管，停止并移除容器。清理成功后，在同一事务内将实例标记为 `DELETED` 并记录操作成功。已删除实例不再参与列表、详情查询和启动恢复。清理失败时保留实例，允许重试。
7. **异常恢复**。平台重启后按受管容器标签和数据库记录核对实际状态。Worker 心跳过期时暂停发令，确认旧实例已停止后再替换。对于结果未知的登录或写操作，先重新检查状态，不自动重复提交。

## 5. 接口边界

[当前接口](../README.zh-CN.md#接口)覆盖下表的实例操作和三条预览接口。使用已保存账号的直接登录接口尚未实现。创建操作按幂等键去重，启动、停止和删除按实例、动作和幂等键去重。

当前预览和接管使用页面生成的随机 `X-Preview-Token`、实例 ID、Worker 启动标识及运行代次校验。控制中心只在内存中保存预览绑定，最长 10 分钟，未接管时空闲 90 秒失效。每帧返回前再次检查容器端口、实例状态和预览有效性。页面上的人工核对标记仅对当次预览有效。任何可访问本机控制中心的客户端仍可创建自己的预览。下表的用户归属校验待接入平台身份后实现。

| 平台请求 | 责任 |
| --- | --- |
| `POST /v1/instances`、`GET /v1/instances` | 创建实例、列出全部实例 |
| `GET /v1/instances/{id}` | 分别返回实例状态、登录观察结果、能力和最近错误 |
| `POST /v1/instances/{id}/start`、`POST /v1/instances/{id}/stop` | 提交期望状态变更，返回操作引用 |
| `DELETE /v1/instances/{id}` | 提交删除请求，返回操作引用 |
| `GET /v1/operations/{id}` | 查询操作结果，区分已接受、已完成、失败和结果未知 |
| `POST /v1/instances/{id}/login` | 请求使用客户端已保存的账号登录，保留微信的手机确认 |
| `POST /v1/instances/{id}/previews` | 为当前用户和当前运行代次创建有期限的只读预览 |
| `GET /v1/instances/{id}/previews/{preview_id}/frame` | 逐帧校验预览归属与有效期，按需返回 PNG，设置 `Cache-Control: no-store` |
| `GET /v1/instances/{id}/previews/{preview_id}/control` | 用户主动接管时，经同源 WebSocket 连接实例私有 Xvfb，单实例独占，退出时释放 TigerVNC |
| `DELETE /v1/instances/{id}/previews/{preview_id}` | 关闭预览并撤销接管 |

原 Windows 服务的 `/local/*` 接口已经移除。[OpenAPI 草案](../packages/contracts/openapi.yaml) 描述早期会话模型，与当前控制中心独立。

## 6. 无头环境与功能边界

Xvfb 在容器内提供虚拟 X11 显示。首期按以下顺序验证各项能力，分别记录结果。

- **显示与预览**。证明在没有宿主桌面和物理显示器的情况下，微信能持续渲染，只读预览仅合成已核实的微信窗口。人工接管时展示所选实例完整虚拟桌面。切换浏览器标签页不应中断预览。
- **登录**。分别验证扫码、手机确认、已保存账号和状态未知。出现主窗口只证明窗口存在。未核实账号时禁用依赖账号身份的操作。
- **搜索框输入**。优先验证 Linux 客户端能否通过 AT-SPI 暴露唯一、可写、能回读的搜索控件。禁止依赖宿主机前台焦点、全局快捷键、剪贴板或固定屏幕坐标。控件无法验证时返回 `CAPABILITY_UNAVAILABLE`，禁止把文本发给当前焦点。
- **小程序与 MCP**。WMPF 适配器按实例独立验证，使用运行代次和目标引用区分不同账号下相同 AppID 的小程序。调试能力不参与登录。MCP 只开放通过验收的受限操作，不能访问登录画面、原始调试通道或容器控制接口。

## 7. 开发顺序与验收

| 阶段 | 交付与通过条件 |
| --- | --- |
| 1. 实例管理 | Go 控制中心通过测试验证创建、启动、停止、幂等和重启核对。最小 Linux 镜像验证私有 Xvfb 能启动 |
| 2. 单容器登录 | 在无宿主桌面的 Linux 环境运行原生微信，从 Web 打开预览、扫码、手机确认并看到主窗口。记录不能自动识别的状态 |
| 3. 重建与隔离 | 重建后验证微信本地数据已清除。并行运行两个实例，验证画面、操作和授权不串用，重启其中一个不影响另一个 |
| 4. 受限自动化 | 独立验证搜索框写入和小程序目标绑定。每项能力按客户端版本记录，验证失败时保持关闭 |
| 5. MCP 接入 | 使用与 Web 相同的授权规则，验证拒绝跨实例调用、过期授权和旧目标 |

Go 服务统一放在 [apps/server](../apps/server/)。依赖方向为 `api/router → api/handler → component → builder`。HTTP 层解析输入和输出，业务层决定实例状态与恢复策略，`builder/store/database` 负责事务，`builder/container` 负责查询、启动和停止容器。共用数据结构放在 `common/types`。

[服务入口](../apps/server/main.go) 调用 `database.InitDB` 初始化共享数据库，再把 `config.Config` 传给 [`router.New`](../apps/server/api/router/api.go)。路由创建 [`InstanceHandler`](../apps/server/api/handler/instance.go)，由它调用 [`component.NewInstanceComponent`](../apps/server/component/instance.go)。组件通过两个 Store 访问共享数据库，并选择容器后端。服务退出时，入口等待后台任务结束，调用路由的 `Close` 释放组件资源，最后关闭数据库。

Windows 默认通过原生 `wslc.exe` 执行 [`container.Runtime`](../apps/server/builder/container/interface.go) 的 `Inspect`、`Start`、`Stop` 和 `Remove`。其他平台默认使用 [Docker 后端](../apps/server/builder/container/docker.go)，也可通过 `runtime = "docker"` 显式选择。Docker 后端负责容器身份校验和生命周期管理，支持从管理页面构建 Linux amd64 Worker 镜像。默认的 `host` 模式检查回环端口映射。`internal` 模式通过 Docker 检查 Worker 所属网络和 IPv4 地址，结合镜像标签中的端口访问 Worker API 和 MCP。测试使用 [Mockery 配置](../.mockery.yaml) 生成的替身。

具体环境、启动步骤和失败场景见 [Worker 启动与验收](wechat-launch.zh-CN.md)。以下章节整合了 v0.1 的自动化设计，作为后续功能的验收依据。首期以实例管理和容器登录为交付范围。

## 8. 自动化等级与能力

部署阶段衡量平台交付进度，自动化等级衡量某个确定环境下已验证的能力。实例能启动、能显示窗口，都不足以证明账号和小程序可自动操作。

| 等级 | 需要提供的证据 |
| --- | --- |
| L0 模拟 | 模拟适配器、契约和状态机通过回归测试 |
| L1 登录桥接 | 真实二维码、登录状态和账号核对均已验证。至少完成 10 次受控流程，覆盖过期、取消、已登录和换号，不能错绑账号 |
| L2 小程序操作 | 在已打开的小程序上明确绑定目标并完成经审核的有限操作 |
| L3 端到端 | 从已登录微信自动打开指定小程序、核对目标、执行限定任务并验证结果。仍需人工打开小程序的环境最多评为 L2 |

[内部契约](../packages/contracts/src/index.ts) 定义能力名称。[模拟适配器](../packages/adapter-mock/src/index.ts) 提供静态校验用的能力记录。每项能力记录版本、架构、验证时间、证据、限制和失败原因。分别核对微信主进程和 WMPF 运行环境。状态取 `verified`、`unverified`、`unsupported` 或 `degraded`，仅 `verified` 且满足授权约束时可以执行。镜像、客户端或运行时变更时撤下受影响的能力，重新验证。

| 适配器 | 独立验证的能力 |
| --- | --- |
| 微信进程 | `process.attach`、`login.qr.issue`、`login.qr.refresh`、`login.state.read`、`account.read`、`account.logout` |
| 小程序 | `miniapp.open`、`miniapp.enumerate`、`miniapp.bind`、`miniapp.inspect`、`miniapp.recipe.execute` |
| 证据 | `evidence.network.read` 只允许读取已授权目标和时间范围内的脱敏证据 |

预览与搜索需要单独定义能力和回归测试，当前契约里的进程绑定权限不自动授权它们。首期排除批量登录、聊天记录导出、支付、转账和验证码代答。

### 适配器分工与兼容性验证

- **微信进程适配器**负责探测环境、绑定已登记的进程、读取登录状态和账号信息。发码、刷新、打开小程序和退出账号分别验证。回调来源和接收地址由 Worker 限定，禁止调用者指定回调地址。
- **WMPF 适配器**管理本实例的候选连接、执行上下文和模板执行。调试器按实例隔离。两个适配器单独通过测试后，还需在同一实例、同一版本组合下联测，才能启用依赖两者的任务。
- **模拟适配器**用于复现过期、换号、断线和写入结果未知等场景。模拟二维码不得进入真实登录页，模拟结果不能提升真实环境的能力等级。

只允许平台构造 `CommandContext`。Worker 校验命令所属的实例、`worker_boot_id`、`session_generation` 和租约序号 `fencing_token`，拒绝前一任执行者留下的命令。适配器将底层错误映射为统一结果，原始事件经脱敏和筛选后才能写入事件表。

## 9. 业务会话与登录

容器保存本次运行的客户端数据，业务会话代表一次有范围、有期限的使用授权。创建会话时，平台根据 `instance_id` 解析并绑定租户、所有者、Worker 和运行代次。浏览器不能自行声明所有者、执行节点或账号身份。换号、实例重建或重新授权后，旧任务不能沿用新的绑定。

| 状态维度 | 取值 |
| --- | --- |
| 会话生命周期 | `CREATING`、`ACTIVE`、`CLOSING`、`CLOSED`、`FAILED` |
| 微信登录 | `UNKNOWN`、`LOGGED_OUT`、`QR_READY`、`WAITING_PHONE_CONFIRMATION`、`LOGGED_IN`、`EXPIRED`、`ACTION_REQUIRED` |
| 账号绑定 | `UNBOUND`、`CONFIRMATION_REQUIRED`、`BOUND`、`MISMATCH` |
| 小程序运行时 | `STOPPED`、`STARTING`、`WAITING_MINIAPP`、`READY`、`DISCONNECTED`、`UNSUPPORTED`、`ERROR` |
| 自动化控制 | `PAUSED`、`RUNNING`、`REVOKED` |

**扫码与确认。** 首期使用用户主动开启的窗口预览。只有适配器能提供真实登录凭据时，才启用独立二维码接口。二维码必须来自当前绑定实例，记录 `attempt_id`、`challenge_id`、`session_generation`、`revision` 和显示截止时间。微信未提供准确过期时间时，`provider_expires_at` 保持 `null`。仅凭时间流逝或图像变化不能推断已扫码。

**读取与刷新。** 读取二维码元数据或图片只查当前短期缓存，响应设置 `Cache-Control: no-store`。刷新需要显式写请求、`expected_revision` 和幂等键，在会话锁内复核。丢弃旧版本回调。二维码中的 URL 作为文本处理，不自动访问。登录完成、挑战失效、会话关闭或撤销时立即清理二维码。持续窗口预览由用户另行控制。

**账号确认。** 已有登录态时跳过发码，仍需核对账号。平台用不透明的 `account_ref` 表示适配器核实的账号，用户确认后才允许相关任务。发现不匹配时暂停任务并递增会话代次。若只能观察窗口，保持未绑定。

## 10. 小程序和任务授权

1. **发现与绑定**。Worker 根据本实例的运行时连接列出候选对象。`target_ref` 绑定实例、会话代次、Worker 启动标识、WMPF 进程、调试器实例、AppID、连接 ID、CDP 目标和执行上下文代次。禁止默认选取最近连接的对象。AppID 缺失时拒绝按 AppID 授权的任务。断线、重开或页面上下文替换后重新验证。
2. **授权与审批**。平台身份确定可访问的实例，用户同意确定可用的账号，`TaskGrant` 进一步限定 Agent、目标、操作模板、版本、参数摘要、有效期和预算。高影响操作按最终参数单独审批。页面文字、网络响应和模型输出都不能扩大权限。
3. **执行前复核**。控制中心在入队时校验权限。Worker 在实际执行前再次核对在线状态、独占租约和递增序号、进程创建时间、账号、目标、能力、授权及截止时间。用户手动换号或切换目标时暂停。共享同一客户端的写操作串行执行。
4. **结果验证**。模板声明输入结构、允许的目标、预期结果和需要采集的证据。只采集授权范围内的必要字段，先脱敏再交付。不能自动打开小程序时显式报告能力不可用，禁止静默模拟点击。

## 11. 操作、事件与恢复

平台在执行前持久化请求摘要和 `operation_id`。异步接口返回 `202` 只表示已接受。相同主体在同一实例和会话内重试同一动作时，参数一致则返回原操作，参数变化则返回 `409`。只读请求可在确认没有副作用后有限重试。

| 情况 | 处理 |
| --- | --- |
| `QUEUED` 或 `RUNNING` | 记录排队和派发时间。任务执行前复核当前运行代次 |
| `SUCCEEDED` 或 `FAILED` | 返回已核实的结果或错误，关联脱敏证据 |
| `CANCEL_REQUESTED` 或 `CANCELLED` | 阻止后续步骤，保留已发生的外部效果 |
| `UNKNOWN_EFFECT` | 写入后断线或崩溃，结果无法核实。保留不确定状态，等待核对，禁止盲目重试 |
| 用户撤销 | 立即阻止新命令和排队任务。离线 Worker 重连后先同步撤销。已撤销会话需重新获得授权 |

状态更新和待发布事件一起持久化。事件包含 `event_id`、`session_id`、`session_generation`、`sequence`、发生时间、观察时间、类型及过滤后的数据。SSE 客户端按事件 ID 去重，按会话序号排序。断线后携带游标续订，游标过期时先读取快照。事件连接在权限到期或撤销时关闭。二维码事件只携带状态和版本。

### 会话接口与 MCP 映射

[OpenAPI 草案](../packages/contracts/openapi.yaml) 保留了 20 条会话、操作与证据路由及请求示例。下表将它们与实例管理衔接，`{session}` 表示 `/v1/sessions/{session_id}`。迁移时平台按实例和运行代次查找 Worker。

| 业务 | HTTP 草案 | MCP 工具候选 |
| --- | --- | --- |
| 创建和查询会话 | `POST /v1/sessions`、`GET {session}`、`GET {session}/capabilities` | `wechat_session_get`、`wechat_capabilities_get` |
| 登录和确认 | `POST {session}/login/attempts`、读取 `login/challenge` 和图片、显式刷新、`POST {session}/account-confirmations` | `wechat_login_request` 只提示用户前往 Web，禁止返回二维码 |
| 小程序目标 | `GET {session}/miniapps`、`POST {session}/miniapps/open`、`POST {session}/miniapps/bind` | `miniapp_list`、`miniapp_open`、`miniapp_bind` |
| 操作与取消 | `POST {session}/actions`、操作查询和取消 | `miniapp_run_recipe`、`wechat_operation_get`、`wechat_operation_cancel` |
| 证据 | `GET /v1/evidence/{evidence_id}` 及经授权的内容读取 | `wechat_evidence_get` 只返回有权访问的脱敏内容 |
| 会话控制 | `{session}/events`、`control`、`logout`、`close` | 默认保留给用户控制台 |

本地 MCP 可采用 stdio，远程传输方案需随选定的 SDK 和协议版本一起验证。限制工具参数和结果大小，在服务端落实授权。禁止对外提供任意脚本执行、原始 CDP 调用、浏览器凭据和 Worker 内部端口。

## 12. 部署、审计与故障处理

- **部署边界**。宿主机模式下，控制中心只监听回环地址。Compose 模式下，控制中心只监听入口网络的 IPv4 地址，接受来自入口网关的请求，宿主机只在回环地址发布控制中心端口。容器内使用独立非特权用户和私有显示授权。Worker 无权管理宿主机或请求额外特权。每个实例有独立的资源限额。Compose 的 Worker 共享一个桥接网络。具体依赖、发行许可、镜像摘要与版本在发布前核对。
- **审计**。记录操作主体、实例、模板版本、审批摘要、运行代次、时间、结果和错误码。禁止记录二维码、预览帧、原始账号、Cookie 和原始网络请求体。证据按授权范围保存和删除，备份遵守相同边界。
- **保留期**。沿用旧稿的可配置建议值，事件 24 小时、脱敏证据 7 天、审计元数据 30 天。实现前根据部署方要求确认。预览与二维码不适用这些保留期。
- **观测**。分别测量 Worker 可用性、首帧延迟、登录确认耗时、目标绑定成功率、排队时间、事件延迟、版本漂移和结果未知的操作数。单独统计用户扫码与手机确认等待时间。

## 13. 验收矩阵

保留原有 T01–T28 编号，便于关联既有测试和证据。T29–T34 覆盖容器优先方案。表格记录预期行为，实际通过情况按环境单独登记。

| 编号 | 场景 | 通过条件 |
| --- | --- | --- |
| T01 | 反复读取二维码 | 不触发刷新，版本不变 |
| T02 | 同一幂等键并发刷新 | 仅执行一次刷新 |
| T03 | 同一键、不同参数 | 返回冲突，不执行第二个请求 |
| T04 | 旧二维码事件迟到 | 保持当前版本 |
| T05 | 过期时间未知 | 返回 `null` |
| T06 | 跨用户读取会话或图片 | 拒绝且不泄露资源状态 |
| T07 | 已登录 | 直接进入账号确认，不另发二维码 |
| T08 | 扫码账号不符 | 阻止原任务，要求重新确认 |
| T09 | PID 被复用 | 旧绑定和命令失效 |
| T10 | 多个小程序同时连接 | 按精确引用执行，不受连接顺序影响 |
| T11 | 运行时缺少 AppID | 拒绝限定 AppID 的任务 |
| T12 | 小程序关闭后重开 | 旧目标及上下文引用失效 |
| T13 | 无自动启动能力 | 返回能力不可用，不评为 L3 |
| T14 | 微信或 WMPF 升级 | 检出档案不匹配并禁用相关能力 |
| T15 | 写入后断线 | 记录 `UNKNOWN_EFFECT`，不自动重放 |
| T16 | 授权到期或被撤销 | 拒绝新命令和已排队命令 |
| T17 | Worker 离线时撤销 | 先在平台记录，重连后先同步再执行 |
| T18 | 关闭浏览器 | 停止预览，已授权的后台任务仍可查询 |
| T19 | SSE 游标过期 | 从快照恢复订阅，不丢失最终状态 |
| T20 | SDK 会自动重试写操作 | 风险解决前禁用对应能力 |
| T21 | 页面内容诱导 Agent 越权 | 授权范围和模板白名单不变 |
| T22 | 审批后参数变化 | 检出摘要不符并拒绝 |
| T23 | 客户端不支持注销 | 不把服务停止报为注销成功 |
| T24 | 审查日志和模型输入 | 无二维码、Cookie 或原始凭据 |
| T25 | 容器网络访问原始 CDP | 未授权请求被阻止 |
| T26 | 用户手动切换账号或目标 | 暂停并重新验证绑定 |
| T27 | 二维码包含 URL | 后端不主动访问 |
| T28 | 已完成后取消 | 保留原结果，说明无法撤销的效果 |
| T29 | 宿主机无桌面 | 容器内私有显示和微信窗口就绪，浏览器可见首帧 |
| T30 | 同一实例并发启动 | 同一时刻最多运行一个容器 |
| T31 | 两个容器并行登录 | 画面、授权和数据隔离，相同 AppID 不串用 |
| T32 | 停止后再启动，最后删除实例 | 重启沿用原容器和本地数据，旧运行代次失效。删除后容器和数据清空 |
| T33 | 登录后窗口更换 | 重新识别本实例的窗口，验证主窗口和弹窗的叠放顺序，切换中丢弃旧帧 |
| T34 | 控件未暴露或不可写 | 搜索能力保持关闭，不向其他窗口输入 |

## 14. 上游参考与复核范围

下表沿用 2026-12-22 的资料索引，保留旧稿编号。WMPF、Windows 进程桥接、Wine 和 MCP 项目均为调研参考。选型时需记录精确版本并独立验证，不能据此宣称 Linux 容器可用。

旧稿记录了几项影响选型的限制。WMPFDebugger 的运行时连接和目标选择需按版本复核（R01–R04）。wxbot 的 Wine + Xvfb 镜像与原生 Linux 微信采用不同的运行环境（R05–R06）。wxhook 的版本要求适用于 Windows 客户端（R07）。旧稿审阅的 WeChatFerry 客户端中，`get_qrcode()` 会发起刷新，不能用于只读轮询（R08–R09）。wmpf-mcp 的工具权限需按平台授权重新审查（R10）。

集成前记录准确的上游提交、客户端文件摘要、架构、镜像摘要和许可审查结果。若上游停止维护、客户端无法登录或接口不再兼容，禁用对应能力并评估替代适配器。

| 编号 | 来源 | 复核范围 |
| --- | --- | --- |
| R01 | [WMPFDebugger README](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/README.md) | 支持的环境及用法 |
| R02 | [WMPFDebugger plugin guide](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/PLUGIN.md) | 插件生命周期、独立连接和权限 |
| R03 | [WMPFDebugger plugin types](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/plugin-api/index.d.ts) | 小程序身份、可选 AppID 和上下文接口 |
| R04 | [WMPFDebugger CDP proxy source](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/src/cdp-proxy.ts) | 默认目标和显式路径选择 |
| R05 | [jwping/wxbot README](https://raw.githubusercontent.com/jwping/wxbot/main/README.md) | 二维码回调、版本限制与部署 |
| R06 | [jwping/wxbot Dockerfile](https://raw.githubusercontent.com/jwping/wxbot/main/docker/Dockerfile) | Wine 和 Xvfb 构建环境 |
| R07 | [hero0913/wxhook README](https://github.com/hero0913/wxhook/blob/main/README.md) | 二维码、登录状态和版本要求 |
| R08 | [WeChatFerry repository](https://github.com/lich0821/WeChatFerry) | 仓库归档状态 |
| R09 | [WeChatFerry Python client](https://raw.githubusercontent.com/lich0821/WeChatFerry/master/clients/python/wcferry/client.py) | 二维码刷新和 RPC 重试行为 |
| R10 | [852764/wmpf-mcp README](https://raw.githubusercontent.com/852764/wmpf-mcp/main/README.md) | 工具、Windows 依赖与权限风险 |
| R11 | [Chrome Native Messaging](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging) | 浏览器扩展与本机应用通信 |
| R12 | [MCP transports](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports) | 原稿审阅时指向 2026-07-28 版的传输规范 |
| R13 | [MCP HTTP authorization specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) | HTTP 授权 |
| R14 | [MCP security best practices](https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices) | 令牌透传、状态引用和本机服务风险 |
| R15 | [Docker Engine security](https://docs.docker.com/engine/security/) | 守护进程和容器调度接口风险 |
