# productContext — termux-panel

## 为什么做

宝塔、1Panel 这类面板在 Termux + proot 里装不上：它们假定有 systemd 和 Docker，而 proot 两个都没有。
手机当小服务器还叠加一层 Android 限制：SELinux 拒绝读 `/proc/stat`、`/proc/net`、`/sys/class/power_supply`，
proot-distro 还会拿静态假文件 bind-mount 到这些路径 —— 能打开、格式正确、数字是编的，比直接报错更难查。

这个项目反过来：按 proot 实际提供的能力设计。读不到的指标就明确显示「不可读」并说明原因，
不拿 0 冒充真实读数。

## 目标用户

在 Android 手机（Termux + proot-distro，实测设备为 SM7125 / pm6150 一类）上跑少量自托管服务、
用手机浏览器或局域网内电脑来管理的人。单人使用，单密码认证。

## 核心流程

1. PC 上 `.\build.ps1` 交叉编译出 `panel-linux-arm64`。
2. scp 到手机 → `cp panel.yaml.example panel.yaml` → `./panel -set-password` → `./panel`。
3. 浏览器打开概览 / 服务 / 文件 / 终端 / 设置。
4. 开机自启：Termux:Boot 插件 + `deploy/termux-boot-panel.sh`（先 `termux-wake-lock` 保 WiFi，再进 proot 启动面板）。

## UX 目标

- 中文界面，移动端可用（弹窗里的长表单要能滚动）。
- 实时性优先：指标 SSE、终端 WebSocket、服务日志 tail。
- **诚实指标**：区分「真的 0」和「读不到」（`has_cpu` / `has_load` / `has_net` 标志位），概览页列出不可读原因。
- 故障可诊断：`./panel -diag` 不需要密码和监听端口，就能逐项探测数据源可读性。
