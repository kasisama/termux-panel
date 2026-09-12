# projectbrief — termux-panel

## 一句话定位

跑在 Termux + proot 里的轻量 Web 控制面板：实时指标、服务托管、文件管理、网页终端。
前端经 `go:embed` 编进单个静态 arm64 二进制，**部署就是上传一个文件**。

## 核心需求

- **单文件部署**：`linux/arm64` 静态链接（`CGO_ENABLED=0`），不需要 systemd、Docker 或任何运行时。
- **指标**：CPU / 内存 / 磁盘 / 网络 / CPU 温度 / 电池（温度、电流、可选电量），SSE 实时推送 + 24h 环形历史。
- **服务**：面板自己就是 supervisor —— 网页上新建 / 编辑 / 删除 / 启停 / 崩溃指数退避重拉 / 日志 tail。
- **文件**：浏览 / 上传（含整个文件夹，保留目录结构）/ 下载 / 在线编辑 / 新建目录 / 重命名 / 删除 /
  多选剪切复制 / zip·tar 系列在线解压；两层路径校验防目录穿越与软链接逃逸。
- **终端**：xterm.js + pty 的浏览器真 shell，同源 WebSocket。
- **安全**：argon2id 密码哈希 + 服务端 session + CSRF token；没设密码时拒绝启动。

## Scope 边界

- 不做 systemd / Docker 托管 —— proot 里两者都没有。
- 不绑 1024 以下端口 —— proot 是假 root，没有 `CAP_NET_BIND_SERVICE`。
- 不做全局进程视图 —— Android hidepid 只允许看到自己 UID 的进程。
- 不支持 `.xz` / `.7z` / `.rar` 解压 —— 标准库没有解码器，不为它引入第三方依赖。
- 不把端口转发到公网 —— Cookie 不设 `Secure`（局域网明文 HTTP）；外网访问用 Tailscale。
