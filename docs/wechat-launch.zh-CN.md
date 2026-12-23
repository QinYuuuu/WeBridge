# WeBridge 微信客户端启动设计（Windows 与 Linux）

**状态为设计草案。** 当前版本已支持 Windows 本机启动，并按服务端操作系统读取 `[wechat.windows]` 或 `[wechat.linux]`。Linux 客户端启动与显示管理尚未实现。

## 1. 选型

建议沿用现有 Web 按钮和本机接口，由 WeBridge 自己实现平台选择、微信定位、重复启动保护和启动结果判断。Linux 无桌面时，直接使用发行版提供的 `xvfb-run`、`Xvfb` 和 `xauth`。Windows 开发、安装和测试均无需这些工具。

| 方案 | 能复用的部分 | 对当前需求的影响 |
| --- | --- | --- |
| 引入 [WechatOnCloud](https://github.com/Gloridust/WechatOnCloud) | 容器内运行原生微信和 Xvfb | 还要协调容器、实例面板和 KasmVNC，与现有控制台重叠 |
| 引入 [dsh-wechat-mate](https://github.com/RayHWMC/dsh-wechat-mate) | 无桌面条件下运行微信 | 引入 Rust 助手和 X11 窗口操作，超出启动需求 |
| **复用系统 Xvfb 工具，自行编写启动逻辑** | 自动分配显示号、生成显示授权、正常退出时清理 | 保留现有鉴权与接口，只新增 Linux 启动分支 |

只参考上述项目的部署方式。首版不复制上游源码、不增加 Git 子模块，不要求 Docker、Wine、完整桌面、VNC 或 noVNC。Qt Offscreen 暂不采用。

**用户能看到什么**　Windows 下点击“打开微信”后，控制台通过 `GET /local/wechat/login-state` 检测本机微信窗口。若微信显示已保存的账号，用户核对账号后可点“直接登录”。此时 `POST /local/wechat/login` 重新检查窗口和控件，调用唯一可用的登录按钮，继续等待微信响应。若微信显示扫码页，用户可在同一电脑上选择微信登录窗口，扫描网页本地预览中的二维码。手机确认由微信处理。浏览器不向服务端发送窗口画面。Linux 桌面及 Xvfb 模式仍在规划中，虚拟显示中的首次登录尚待解决。

**持续预览**　预览独立于登录检测。连接本机后，用户可以从 `GET /local/wechat/processes` 返回的列表选择微信进程。页面携带浏览器会话内的引用，逐帧请求 `POST /local/wechat/preview/frame`。Windows 子进程核对可执行文件、桌面会话、PID 和进程创建时间，在同一进程内重新定位唯一的可见主窗口，再通过 PrintWindow 渲染 PNG。画面仅在本机传输，禁止缓存。登录后可能显示聊天内容，停止预览或关闭页面后不再请求画面。进程退出后必须重新选择。用户也可以选择由浏览器共享单个窗口，窗口关闭时结束。

## 2. 部署与模块边界

```text
浏览器“打开微信”
        │  POST /local/wechat/launch
        ▼
本机 HTTP 服务 ── 身份校验、CSRF、请求去重
        │
        ▼
启动器（按服务端 process.platform 选择）
        ├─ win32 ──────────────── Windows 桌面 → Weixin.exe / WeChat.exe
        └─ linux ─┬─ 有可用显示 ── 当前 Linux 桌面 → 原生微信
                  └─ 无可用显示 ── xvfb-run → 私有 Xvfb 显示 → 原生微信
```

首版沿用本机部署。Windows 上运行的 Node 服务不会自动进入 WSL，也不会跨主机启动 Linux 程序。验证 Linux 分支时，在 Linux 环境中单独运行服务和原生微信。需要从外部访问时另行设计远程 Worker 的认证与传输，保留现有回环地址监听。

| 拟用位置 | 职责 |
| --- | --- |
| `apps/server/src/http.ts` | 保留现有鉴权和并发合并，将启动结果转换为 HTTP 响应 |
| `apps/server/src/wechat.ts` | 保留统一入口，按服务端平台分派，定义启动结果和错误 |
| `apps/server/src/platform/desktop.ts` | 串行调度 Windows 检测，在独立的 Node.js 子进程中执行原生调用。单次超时 8 秒，空闲 15 秒后退出 |
| `apps/server/src/platform/windows.ts` | 通过 Koffi 调用 Win32，检查同一桌面会话的微信进程、可执行文件路径和可见窗口 |
| `apps/server/src/platform/uia.ts` | 通过 Windows UI Automation 识别窗口、聚焦登录页并读取可见登录控件。仅在用户请求直接登录时激活登录按钮，向服务端返回状态，不返回账号名 |
| `apps/server/src/platform/linux.ts` | 识别当前用户的微信进程，校验配置路径，检查显示环境及依赖，启动并验证 |
| `apps/web/app.js` 与 `index.html` | 使用跨平台文案，根据服务端返回结果区分桌面、虚拟显示和未知显示 |

本机启动独立于模拟会话，关闭或撤销模拟会话不终止真实微信。沿用[架构文档第 21 节](architecture.md#phase-b-real-login-bridge)的阶段划分，启动测试不授予 `process.attach`、读取登录状态或小程序控制能力。保留现有 Windows 示例兼容性档案，Linux 验收结果单独记录。

**Windows 已保存账号登录**　在微信 4.2.1.57 中，“进入微信”的 `mmui::XOutlineButton` 和内部文字同名。程序只匹配按钮，确认其唯一、可见、可用并持有焦点后，向该进程的 `mmui::LoginWindow` 定向发送一次回车按下与释放消息。其他受支持的按钮仍使用 UI Automation Invoke。每次请求只走其中一条路径，不自动重试。网页继续轮询，若仍停在账号页，由用户决定是否重试。仅凭通用 Qt 窗口类名无法识别主窗口，返回 `UNKNOWN`。

## 3. Linux 启动决策

1. **查重**。先检查本服务正在处理的启动请求，再按当前用户 UID 和 `/proc/<pid>/exe` 的实际路径识别已有微信主进程。排除其他用户、同名无关程序和辅助进程。发现已有实例时返回 `already_running`，不切换显示、不抢占进程。
2. **定位程序**。从 [config.example.toml](../config.example.toml) 创建项目根目录的本机配置 `config.toml`。Linux 部署时将 `wechat.linux.path` 设置为本机原生微信的绝对路径，例如 `/opt/wechat/wechat`。解析符号链接，验证绝对路径、普通文件和执行权限。缺失或无效时直接报错。
3. **选择显示**。配置项 `wechat.linux.display` 已支持以下三个值，表中行为待实现。使用普通用户运行，探测与启动使用同一用户身份。只对子进程设置显示相关变量，不修改整个 Node 进程的环境。

   | 配置 | 行为 |
   | --- | --- |
   | `auto`（默认） | 有可访问的图形会话时复用它。未配置显示时走 Xvfb。若配置了显示但无法访问，提示修复授权或显式选择 Xvfb，避免窗口意外隐藏 |
   | `desktop` | 要求可用桌面，缺失或无权访问时返回错误 |
   | `xvfb` | 即使已有桌面也使用虚拟显示，方便 Linux 验收及固定部署 |

   不能仅凭 `DISPLAY` 或 `WAYLAND_DISPLAY` 非空判断可用。X11 可用限时的 `xdpyinfo` 探测连接。纯 Wayland 客户端兼容性单独验证，未经验证时提示使用 XWayland 或显式选择 Xvfb。

4. **启动**。桌面模式直接调用已验证的可执行文件。虚拟显示模式先检查 `xvfb-run`、`Xvfb`、`xauth`，再通过 Node 的 `spawn` 传递固定参数数组，关闭 shell。以下示意假定已将客户端解析为 `/opt/wechat/wechat`。

   ```sh
   xvfb-run -a -s "-screen 0 1280x720x24 -nolisten tcp" /opt/wechat/wechat
   ```

   [xvfb-run 手册](https://manpages.debian.org/bookworm/xvfb/xvfb-run.1.en.html)说明了显示号分配、授权文件和退出清理机制。保留 X 访问控制，不固定 `:99`，不开启 X11 TCP 监听。虚拟显示子进程不继承冲突的 Wayland 或 Qt 离屏设置。按客户端实际需求验证 D-Bus 和字体依赖。
5. **验证结果**。创建 `xvfb-run` 进程后，最多等待 10 秒，确认其进程树中出现预期微信主进程并连续存活 2 秒，再报告 `started`。这两个时长是首轮测试参数。包装器提前退出、微信崩溃、超时均不能报成功。超时时状态未明，下一次请求先重新检查进程，禁止自动重复拉起。

### 生命周期与失败恢复

- 同一用户首版只管理一个微信实例。除现有 HTTP 并发合并外，Linux 在用户私有运行目录内用文件锁串行化“检查、启动、验证”，覆盖多端口服务并发。锁内重新检查进程，检查结束再释放锁。
- 采用独立进程组启动，服务重启后重新识别存活的微信。正常退出时由 `xvfb-run` 清理显示与临时授权。失败时只回收本次创建且已核实归属的资源，禁止按名称批量结束微信或 Xvfb。
- **首个实机验证点**是安装包的启动脚本是否保持前台运行。`xvfb-run` 在被包装的命令退出后会关闭显示。若脚本派生微信后立即退出，优先确认能否直接启动前台主程序。若不能，改为独立托管 Xvfb 并跟踪微信主进程生命周期，通过退出和重启测试后再启用。

## 4. Web 接口与反馈

沿用 `POST /local/wechat/launch` 和空 JSON 对象 `{}`，保留本机用户 Cookie、Host/Origin 校验、CSRF 令牌与幂等键。浏览器不能传入路径、命令、环境变量、显示号或远程主机。重复使用同一幂等键重放原结果，新点击用新键重新检测。

保留现有 `status` 字段，建议增加 `platform` 和 `display`。下面是拟议响应。

```json
{ "status": "started", "platform": "linux", "display": "xvfb" }
```

| 结果 | 控制台提示 |
| --- | --- |
| `started` + `desktop` | 已启动微信，请在运行服务的电脑上完成登录。 |
| `started` + `xvfb` | 微信已在虚拟显示中启动。当前页面无法展示登录二维码。 |
| `already_running` | 检测到微信正在运行，未重复启动。已有实例的显示环境无法确认时返回 `unknown`。 |
| 422 · `WECHAT_NOT_FOUND` | 请安装原生微信或检查服务端配置的路径。 |
| 422 · `DISPLAY_UNAVAILABLE` | 当前桌面不可用，请检查显示权限或配置虚拟显示。 |
| 422 · `XVFB_NOT_FOUND` | 提示缺少的工具及对应安装包。Debian / Ubuntu 使用 `xvfb` 和 `xauth`。 |
| 503 · `WECHAT_LAUNCH_FAILED` | 启动失败或进程提前退出，提示查看服务日志。 |
| 503 · `WECHAT_LAUNCH_TIMEOUT` | 尚未确认微信启动，请先检查现有进程。 |

日志仅记录请求 ID、平台、显示模式、耗时、阶段、错误码和退出码。响应和日志不包含原始环境、X 授权凭据、二维码或未经处理的子进程输出。

## 5. 从 Windows 开发到 Linux 验收

| 顺序 | 环境 | 验收条件 |
| --- | --- | --- |
| 1 | Windows 开发机 | 先覆盖当前启动、重复点击和鉴权行为。通过注入进程与文件探测结果测试 Linux 决策，不要求开发机安装 Linux 依赖 |
| 2 | WSL2 或隔离的 Linux 测试环境 | 使用独立的 Linux 依赖目录。通过测试用 X11 程序验证显示可连接、未监听 TCP、并发与退出清理。覆盖缺少 xauth、无权限、无显示、错误路径及包装器提前退出 |
| 3 | Linux 原生微信实机 | 记录系统、架构、微信和 Xvfb 版本。分别验证已有桌面与无桌面启动，确认主进程和窗口持续存在、重复点击不重复启动、服务重启可识别、客户端退出后无残留显示 |
| 4 | 回归 | Windows 真实启动和 Edge 流程保持可用。Linux 虚拟显示模式不提示用户去任务栏扫码。自动测试默认不打开真实账号 |

通过第 3 步后才把对应 Linux 版本列为已验证启动环境。若产品要求仅通过 Web 完成首次登录，需另行设计真实登录桥接和授权流程。
