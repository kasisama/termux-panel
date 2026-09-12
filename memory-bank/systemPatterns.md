# systemPatterns — termux-panel

## 进程与包结构

`main.go` 只做组装和生命周期：解析 flag → 加载配置 → 建各子系统 → 挂 `httpapi` →
起采样 goroutine 与 session 清理 → 等 SIGINT/SIGTERM → 10s 优雅退出 → 最后 `sup.StopAll()`
（子进程退出日志要留在面板日志之后）。`setup.go` 放 `-set-password` 的终端交互。

```
main.go / setup.go          flag、-set-password、-diag
internal/config             panel.yaml 读写（Load / SetPassword / SetServices），argon2id
internal/auth               session manager + CSRF middleware
internal/metrics            采样器：proc / cpuidle / netlink / zones / power_supply，SSE + 环形历史
internal/supervisor         进程托管：autostart、指数退避重启、进程组信号、日志环形缓冲、变更回写配置
internal/files              文件管理器：root 白名单、两层路径校验、上传/下载/移动/复制/解压
internal/term               pty + xterm WebSocket
internal/httpapi            路由、handler、gzip、SSE/WS 升级
web/                        Vue 3 前端，Vite 构建到 web/dist，被 go:embed 打进二进制
deploy/termux-boot-panel.sh Termux:Boot 开机脚本
```

## 关键设计决策（附原因）

- **前端编进二进制**：`//go:embed all:web/dist`。所以 `build.ps1` 必须先跑 Vite 再 `go build`；
  仓库里必须保留 `web/dist/index.html` 占位，否则在没构建过前端的机器上 `go build` 直接失败。
- **`CGO_ENABLED=0` + 标准库优先**：交叉编译不需要 arm64 C 工具链，产物真正静态。
  代价是 `.xz` / `.7z` / `.rar` 解压不支持（标准库没有解码器）。
- **面板自己当 supervisor**：不依赖 systemd / supervisord。用进程组管信号，配置变更回写 `panel.yaml`
  （回写不保留手写注释，字段说明始终以 `panel.yaml.example` 为准）。
- **配置文件是唯一持久化状态**：密码哈希、服务列表、电量 zone、采样参数都在 `panel.yaml`；
  `panel.yaml` 已被 `.gitignore` 排除（含密码哈希），仓库里只提交 `panel.yaml.example`。
- **指标诚实性**：proot-distro 会 bind-mount 假的 `/proc` 文件（假 `loadavg` 恒为
  `0.12 0.07 0.02 2/165 765`）。CPU 使用率改用 cpuidle 计数反推；网络走
  `/proc/net/dev` → `/proc/self/net/dev` → `/sys/class/net/*/statistics/{rx,tx}_bytes` →
  自实现 netlink（`RTM_GETLINK` + `IFLA_STATS64`，带 `SO_RCVTIMEO` + deadline）。
- **采样器隔离**：采集跑在独立 goroutine，用容量 1 的 channel 串行化；ticker 不再被采集拖住，
  卡住时丢 tick 并计数，连续丢 3 个打完整 goroutine 堆栈。`Sample` 固定 112 字节
  （24h @ 3s = 28800 点 ≈ 3.08 MiB），`internal/metrics/sampler_test.go` 有结构体大小断言。
- **两层路径校验**（`internal/files`）：先锚定 `/` 做文本归一化吃掉所有 `..`，
  再解析软链接并复查仍在 root 内。压缩包每个条目、移动/复制两端都走这套，
  `files_test.go` / `move_test.go` / `archive_test.go` 覆盖穿越与软链接逃逸。
- **认证**：单密码 argon2id + 内存 session（cookie `HttpOnly` + `SameSite=Strict`）+ CSRF token
  （`X-CSRF-Token`）；登录失败 5 次起指数退避锁定；WebSocket 终端只接受同源连接。
- **HTTP 超时取舍**：只设 `ReadHeaderTimeout` / `IdleTimeout`，不设全局 `ReadTimeout` /
  `WriteTimeout` —— 否则会掐断要开几小时的 SSE 流和终端 WebSocket。

## 数据流

- 指标：`metrics.Sampler` 定时采样 → 环形缓冲 → `/api/metrics` SSE → `OverviewView.vue` + uPlot 图表。
- 服务：`supervisor` 管进程 → 日志进环形缓冲 → `/api/services/{name}/logs` SSE → `ServicesView.vue`。
- 终端：`/api/terminal` WebSocket → `term.Handler` → pty。
- 文件：`httpapi` handler → `files.Manager`（root 白名单 + 两层校验）→ 本地文件系统；
  压缩包在目标目录流式解压，不整包读内存。
