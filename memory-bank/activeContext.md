# activeContext — termux-panel

### 2026-09-12 — 初始化记忆库 + 首次发布到 GitHub

## 本次会话做了什么

- 初始化记忆库（本目录 6 个文件）。
- **发布前隐私清理**（公开仓库不暴露本机信息）：
  - README / `build.ps1` / `web/vite.config.ts` 里的局域网示例 IP 统一替换为 `192.168.1.100`。
  - README 里对真机型号的描述改为「实测设备（SM7125 / pm6150）」，只留芯片组信息，去掉手机型号。
  - README 里另一个自用项目名改为「另一套自用前端项目」。
- `.gitignore` 增补：`/web/.ui-backup-*/`、`*.log` 不进仓库。
- `.agents/`（shadcn-vue 技能配置）按用户确认**随仓库提交**，并同步修正了里面
  "repo is not a git repository" 的过期描述。
- `git init`（main 分支）；本仓库的提交邮箱用 GitHub noreply，不用全局 QQ 邮箱。
- **已推送**到公开仓库 https://github.com/zhunpanc/termux-panel
  （main 分支，首个提交 `6f9639a`，172 个文件）。仓库用 GitHub API 创建（公开、无模板），
  再用本机已存的 GCM 凭证 push。

## 当前焦点 / 下一步

- 仓库已上线，主页：https://github.com/zhunpanc/termux-panel 。
- 可选后续：补 LICENSE；用 GitHub Releases 发 arm64 二进制；给 Go 测试 + 前端构建加 CI。
- 日常改动在本机直接 `git push`；在受限会话里 push 需要 `danger-full-access` 提权
  加本机代理 `http://127.0.0.1:7897`。

## 活跃决策与考量

- 公开仓库里保留 `web/dist/index.html`（README 明确说明它是 `//go:embed` 的占位；
  没有它，没构建过前端的机器 `go build` 会直接失败）。
- 二进制产物 `panel-linux-arm64` 不入库（`.gitignore` 已排除）。
- `.agents/` 入库；`web/.ui-backup-2026-08-28/`（UI 迁移旧备份）只在本地保留、不入库。
- 提交作者邮箱：`96285832+zhunpanc@users.noreply.github.com`（避免公开 QQ 邮箱）。

## 学到的经验

- 沙箱 shell 不能直连外网；用户本机代理 `http://127.0.0.1:7897` 可用。
- Git for Windows 的 schannel 后端在沙箱里报 `SEC_E_NO_CREDENTIALS`；换 `http.sslBackend=openssl` 能绕过。
- 沙箱禁止创建命名管道：git 调起 Git Credential Manager 会报
  `couldn't create signal pipe, Win32 error 5`；以 `danger-full-access` 提权重试后 GCM 正常工作
  （凭证只在本机使用，没有被打印或写入仓库）。
- 本机 GCM 已存 `git:https://github.com`（用户 zhunpanc），带认证的 git 操作不需要重新登录。
