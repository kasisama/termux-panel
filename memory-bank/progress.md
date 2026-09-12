# progress — termux-panel

## 已完成

- **指标**：CPU（含 cpuidle 回退）、内存、磁盘、网络（四级回退 + 自实现 netlink）、CPU 温度、
  电池温度 / 电流 / 可选电量；SSE 推送 + 24h 环形历史；不可读原因逐项展示。
- **服务**：进程列表、启停重启、网页增删改、崩溃指数退避重拉、日志 tail、变更回写 `panel.yaml`。
- **文件**：浏览 / 上传（文件夹保留目录结构）/ 下载 / 在线编辑 / 新建目录 / 重命名 / 删除 /
  多选剪切复制（跨 root 自动降级为复制+删除）/ zip·tar 系列在线解压。
- **终端**：xterm.js + pty WebSocket，同源限制；最多 4 个会话。
- **设置**：电池电量 zone 指认 + 容量；改动写回 `panel.yaml`。
- **安全**：argon2id、服务端 session、CSRF、登录退避锁定、路径穿越两层校验、CSP 无外部来源。
- **构建 / 部署**：`build.ps1` 一条命令交叉编译；Termux:Boot 开机脚本；`-diag` 诊断。
- **前端迁移**：2026-08-28 把手写 UI 组件全部换成 shadcn-vue registry 组件（46 文件），
  旧手写版本备份在 `web/.ui-backup-2026-08-28/`（不入库）。
- **2026-09-12**：初始化 git 仓库与记忆库；发布前隐私清理；**首次公开推送完成** ——
  https://github.com/zhunpanc/termux-panel （main，首个提交 `6f9639a`，172 个文件）。

## 待构建 / 待办

- 尚无 LICENSE 文件（公开仓库建议补一个）。
- 仓库已上线，后续可考虑：Go 测试 + 前端构建的 CI；GitHub Releases 发 arm64 二进制。
- 已知组件偏差尚未迁移（来自 `.agents/skills/shadcn-vue/rules/termux-panel.md`）：
  - `StatTile.vue` 手写 meter div → registry `progress`
  - 手写 `IconLoader2 + animate-spin` → registry `spinner`（LoginView / ServicesView ×2 / FilesView ×2）
  - `TableCell` 里的文字空态 → `TableEmpty`
  - `title="…"` → `tooltip`（App.vue + 三个视图）
  - `<p role="alert">` → `alert`（LoginView.vue）
  - `FilesView` 的按钮行标签页 → `tabs`（可关闭多标签，`Tabs` 不直接建模，需先讨论）
  - `MetricChart` 的 uPlot → `chart`（Unovis）—— **刻意保留**（包体积），不要擅自替换

## 已知问题 / 环境限制

- 绑不了 <1024 端口（proot 假 root，无 `CAP_NET_BIND_SERVICE`）。
- 只能看到面板自己托管的进程（Android hidepid）。
- 系统负载不可读（proot 假 `/proc/loadavg`，没有替代来源）；CPU 使用率不受影响。
- 电量需要在设置页指认 thermal zone（`/sys/class/power_supply` 常被拒）；电流是 78 mA 量化值。
- `.xz` / `.7z` / `.rar` 不支持解压。
- 上传文件夹依赖 `<input webkitdirectory>`，Android 浏览器基本不支持。
- 运行中的服务不能编辑 / 删除（配置与命令必须一致，先停止）。
- 不要端口转发到公网；外网访问用 Tailscale。
- 受限会话里 push 需要 `danger-full-access` 提权（GCM 依赖命名管道）+ 本机代理 `127.0.0.1:7897`。

## 决策演变

- ~~手写 shadcn 风格组件~~ → **2026-08-28 全量换成 registry 组件**。
  原因：手写版本系统性丢了 dark-mode 类（`dark:bg-input/30`、`border-input` 等），主题在多处不对；
  registry 组件普遍带 `data-slot`，可作为审计依据。扩展组件（如 badge 的 `ok` / `warn`）仍允许，
  但要注释标明是项目新增。
- ~~用 systemd / Docker 托管服务~~ → **自研 supervisor**（proot 里两者都不存在）。
- ~~依赖 `syscall.NetlinkRIB`~~ → **自实现带 `SO_RCVTIMEO` + deadline 的 netlink**。
  原因：Android 上被 SELinux 丢弃的 netlink 请求不返回错误、直接没有回复，会把采样器永久挂住。
- ~~手写 `web/dist/index.html` 占位~~ → 保留真实构建产物的 `index.html` 作为占位角色（embed 需要文件存在）。
