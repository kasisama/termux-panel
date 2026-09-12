# techContext — termux-panel

## 技术栈

- **后端**：Go 1.24+，标准库为主；第三方依赖很少（`golang.org/x/crypto/argon2`、`gopkg.in/yaml.v3` 等，见 `go.mod`）。
- **前端**：Vue 3 + Vite + TypeScript + Tailwind v4 + shadcn-vue（new-york / neutral / `@tabler/icons-vue`）
  + reka-ui + vue-sonner + uPlot；包管理用 pnpm。
- **产物**：`linux/arm64` 静态二进制 `panel-linux-arm64`（约 7.7 MB，内含整个前端）。
- **开发机**：Windows + PowerShell；**部署环境**：Android + Termux + proot-distro（Ubuntu），无 systemd / Docker。

## 构建与开发

```powershell
.\build.ps1                         # 先前端后 go build，顺序不能反
.\build.ps1 -Version 0.2.0 -DeployTo 'u0_a123@192.168.1.100:/data/data/com.termux/files/home/'
```

- `web/dist/index.html` 必须存在（`//go:embed` 编译期读取目录）。
- 调前端不用重编译：手机上 `PANEL_WEB_DIR=/root/dist ./panel`；
  或 PC 上 `PANEL_DEV_TARGET=http://192.168.1.100:8080 pnpm dev`（Vite proxy 配了 `ws: true`，终端也能用）。
- UI 浏览器检查：`cd web; pnpm build; pnpm check:ui` —— Node 假 API + 静态服务，
  headless Edge/Chrome 走 CDP 真点「删除→确认」和「选文件上传」；找不到浏览器就跳过（`PANEL_BROWSER` 可指定路径）。
- npm 走 `registry.npmmirror.com`（见 `web/.npmrc`）；非 npm 的出网安装（如 `npx shadcn-vue add`）需要本地代理。

## 约束

- **proot**：绑不了 1024 以下端口；`exec proot-distro login ... --shared-tmp -- /bin/sh -lc "…"` 里要用绝对路径。
- **Android SELinux**：`/proc/stat`、`/proc/loadavg`、`/proc/uptime`、`/proc/version`、`/proc/vmstat`、
  `/proc/net`、`/sys/class/power_supply` 常被拒绝；hidepid 让面板只能看到自己 UID 的进程。
- **内存**：与 Android 共享，LMK 随时会杀进程 —— 启动脚本设 `GOMEMLIMIT=96MiB`；
  概览页实时显示面板自身 RSS / Go 堆 / 协程数。
- **CSP**：不允许任何远程来源，不引外部字体 / CDN，断网可用。
- **Cookie 无 `Secure`**：面板走局域网明文 HTTP；不要端口转发到公网，外网访问用 Tailscale
  （proot 里没有 `/dev/net/tun`，要加 `--tun=userspace-networking`）。
