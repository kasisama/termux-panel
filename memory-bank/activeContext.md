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
- 首次提交已完成，远程 `origin` 指向 `https://github.com/zhunpanc/termux-panel.git`。
- **还没 push**：GitHub 上的 `termux-panel` 公开空仓库还没建；受限沙箱里 Git Credential Manager
  因命名管道限制跑不起来，push 等用户在本机执行（或提高沙箱权限后重试）。

## 当前焦点 / 下一步

- 等 GitHub 上建好空的公开仓库 `zhunpanc/termux-panel`，然后 `git push -u origin main`；
  push 成功后回来更新 `progress.md`。
- 可选后续：给项目补 LICENSE；发布 arm64 二进制走 GitHub Releases。

## 活跃决策与考量

- 公开仓库里保留 `web/dist/index.html`（README 明确说明它是 `//go:embed` 的占位；
  没有它，没构建过前端的机器 `go build` 会直接失败）。
- 二进制产物 `panel-linux-arm64` 不入库（`.gitignore` 已排除）。
- `.agents/` 入库；`web/.ui-backup-2026-08-28/`（UI 迁移旧备份）只在本地保留、不入库。
- 提交作者邮箱：`<GitHub user id>+zhunpanc@users.noreply.github.com`（避免公开 QQ 邮箱）。

## 学到的经验

- 沙箱 shell 不能直连外网，但用户本机代理 `http://127.0.0.1:7897` 可用：
  `git -c http.proxy=http://127.0.0.1:7897 -c http.sslBackend=openssl ls-remote …`
  已经能读到 GitHub 上的公开仓库。
- Git for Windows 的 schannel 后端在沙箱里报 `SEC_E_NO_CREDENTIALS`；换 `http.sslBackend=openssl` 能绕过。
- 沙箱禁止创建命名管道：git 调起 Git Credential Manager 时会报
  `couldn't create signal pipe, Win32 error 5`，所以带认证的 push 在受限沙箱里跑不了。
- 用户本机已存有 `git:https://github.com` 凭证（用户 zhunpanc），本机 push 不需要重新登录。
