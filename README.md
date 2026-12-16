# termux-panel

本分支同时支持 OPPO A9x 的 Android 11 + Magisk + Debian ARM64 chroot 环境。详见 [A9x 部署与验证](deploy/a9x/README.md)。手机电池信息通过只读挂载提供，面板使用普通账户运行。下文保留上游 Termux + proot 用法。

跑在 Termux + proot 里的轻量控制面板：实时指标、服务托管、文件管理、网页终端。
前端编译进二进制，**部署就是上传一个文件**。

宝塔和 1Panel 这类面板在 proot 下装不上，根因不是难度而是前提：它们假定有
systemd 和 Docker，而 proot 两个都没有。这个面板反过来做 —— 按 proot 实际提供的
能力设计，所以不需要 systemd、不需要 Docker、不需要任何运行时。

## 它做什么

- **概览** —— CPU / 内存 / 磁盘 / 网络，加上手机特有的 **CPU 温度和电池温度**。
  SSE 实时推送，24 小时曲线。另外显示面板自身的内存开销。
  读不到的指标显示"不可读"并说明原因，不会拿 0 冒充（见「指标的坑」）。
- **服务** —— 进程列表、启停重启、**网页上直接新建 / 编辑 / 删除**、崩溃指数退避
  重拉、实时日志 tail。面板自己就是 supervisor。
- **文件** —— 浏览、上传（**可整个文件夹**，保留目录结构）、下载、在线编辑、新建目录、
  重命名、删除，以及**多选 + 剪切 / 复制 / 粘贴**（可跨 root，跨文件系统时自动降级成
  复制再删）。压缩包自动识别，可**在网页上直接解压**（见「解压支持哪些格式」）。
- **终端** —— xterm.js + pty，浏览器里的真 shell。
- **设置** —— 配置面板自己发现不了的东西：电池容量，以及从 thermal zone 下拉框里
  指认哪一个是电量（见「指标的坑」）。改动写回 panel.yaml。

## 构建

需要本机有 Go 1.24+、Node 20+ 和 pnpm。一条命令：

```powershell
.\build.ps1
```

产物是 `panel-linux-arm64`，约 7.7 MB，静态链接，包含整个前端。

`build.ps1` 的顺序不能反：**必须先构建前端**，因为 `//go:embed web/dist` 是在
编译期读取目录的。这也是为什么仓库里保留了一个 `web/dist/index.html` 占位文件 ——
没有它，`go build` 在前端从未构建过的机器上会直接编译失败。

想手工来：

```powershell
cd web; pnpm install; pnpm run build; cd ..
$env:GOOS="linux"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"
go build -trimpath -ldflags "-s -w" -o panel-linux-arm64 .
Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED   # 别污染后续 Windows 构建
```

`CGO_ENABLED=0` 是能交叉编译的关键。整个项目刻意避开了任何需要 CGO 的依赖
（这也是 new-api 用 `glebarez/sqlite` 而不是 `mattn/go-sqlite3` 的同一个理由）。

## 部署

把二进制传到手机，进 proot，然后：

```bash
chmod +x ~/panel
cp panel.yaml.example panel.yaml   # 先放配置，按需编辑
./panel -set-password              # 再设密码，交互式输入，不走命令行参数
./panel
```

顺序别反：`-set-password` 把哈希写回 panel.yaml，之后再 `cp` 一次就会把哈希
覆盖成空，面板会拒绝启动。

没设密码时面板拒绝启动 —— 不会退化成无认证可访问。

`panel.yaml` 会被面板改写（`-set-password`，以及在网页上增删改服务时），改写
不保留手写注释，字段说明始终以 `panel.yaml.example` 为准。

开机自启：装 Termux:Boot 插件，把 `deploy/termux-boot-panel.sh` 放进
`~/.termux/boot/`。脚本会先拿 `termux-wake-lock`（同时持有 CPU 唤醒锁和
WifiLock，这是息屏后 WiFi 不掉的关键），再进 proot 启动面板。

## 日志在哪

手工 `./panel` 时日志只在终端里。想留一份文件：

```bash
./panel -log /root/panel.log
```

启动脚本两份都写，因为它们在不同的文件系统里：

| 路径 | 内容 | 从哪看 |
|---|---|---|
| `/root/panel.log` | 面板自己的日志（`-log` 写的），采集卡住时的 goroutine 堆栈在这里 | proot 里面 |
| `/data/data/com.termux/files/home/panel-boot.log` | 上面那些加 proot-distro 自己的输出 | **Termux 里，不是 proot 里** |

第二个容易找不着：proot 里的 `~` 是 `/root`，不是 Termux 的家目录，所以在 proot 里
`ls ~/panel-boot.log` 一定是空的。要么退出 proot 再看，要么直接写全路径。

## 配置

见 `panel.yaml.example`，全部字段都有注释。两个要点：

- `listen` 默认 `127.0.0.1:8080`。要局域网访问改成 `0.0.0.0:8080`。
  **proot 里绑不了 1024 以下端口**，要 80 请在路由器上转发。
- `file_roots` 就是文件管理器的权限边界。列表之外的路径完全不可达，
  指向外部的软链接也会被拒绝。按需收窄。

## 指标的坑（为什么有些数字读不到）

Android 的 SELinux 策略不让普通应用读 `/proc/stat`、`/proc/loadavg`、`/proc/uptime`、
`/proc/version`、`/proc/vmstat`。**proot-distro 不会让这些读取失败，而是 bind-mount
一份静态假文件上去**（见它的 `proot_distro/sysdata.py`，只在真实文件读不到时才挂）。
假的 `/proc/loadavg` 内容恒为 `0.12 0.07 0.02 2/165 765`，假的 `/proc/stat` 计数器
永远不动。

这比读取失败更难查：文件能打开、格式完全正确、解析毫无报错，只是数字是编的。
按差值算 CPU 使用率就恒得 0%，负载就永远是那三个数。

面板现在这么处理：

| 指标 | 情况 |
|---|---|
| CPU 使用率 | 发现 `/proc/stat` 两次采样计数器没动，就判定是假文件，改用 `/sys/devices/system/cpu/cpu*/cpuidle/state*/time`（各核空闲微秒数）反推占用 |
| 系统负载 | 识别出 proot 的固定假值就报"不可读"。**没有替代数据源**，负载是内核算的，拿不到就是拿不到。CPU 使用率能用，所以这个基本不影响判断忙不忙 |
| 网络吞吐 | `/proc/net` 在 Android 10+ 被整体拒绝，而且 proot 不会伪造它。四级回退：`/proc/net/dev` → `/proc/self/net/dev`（同样内容，走进程自己的 procfs，SELinux 标签不同）→ `/sys/class/net/*/statistics/{rx,tx}_bytes` → **netlink `RTM_GETLINK` 直接问内核**（`IFLA_STATS64`，纯 Go 实现，不需要 CGO） |
| CPU 温度 | 按 type 关键字挑出所有 CPU 传感器，每次采样取**最高值** —— 降频看的是最热的那个，而 big.LITTLE 上的 core 0 往往是最凉的 |
| 电池 | `/sys/class/power_supply` 常被拒绝，这时靠 thermal zone 凑齐：type 为 `battery` 的给**温度**，高通 BCL 的 `…-ibat-lvl0` 给**实时电流**（mA，负数=充电，符号也就是充放电状态），**电量**则需要在设置页指认（见下） |
| 内存 / 磁盘 | 不受影响，`/proc/meminfo` 不在 proot 的伪造清单里 |

**thermal zone 里有一半不是温度。** 高通 PMIC 会把电压电流也挂进 thermal 框架 ——
因为 BCL（Battery Current Limit）借用了它那套"传感器 + 触发阈值 + 降频动作"的通用
机制。实测设备（SM7125 / pm6150）：

| zone type | 读数 | 实际含义 |
|---|---|---|
| `pm6150-vbat-lvl0/1/2` | 3438，插拔电池全程不变 | **低压降频阈值**，3438 mV = 88 × 39.0625 mV（VBAT ADC 步长，2500/64）。是配置值，不是实时电压 |
| `pm6150-ibat-lvl0/1` | 156 / 78 / −703 / −468 / 312 | **实时电池电流**，单位 mA。所有取值都是 78.125 mA 的整数倍（IBAT ADC 步长，5000/64）。**负=充电，正=放电** |
| `soc` | 93，与手机显示的电量一致 | **电池电量百分比**（State Of Charge），不是芯片温度 |

所以 `vbat` / `ibat` / `bcl` / `soc` 这几类名字全部不参与温度计算。`ibat` 名字没有
歧义，自动识别；**`soc` 有歧义**（一个读 45 的 `soc` zone，既可能是 45% 电量也可能
是 45℃ 芯片温度，光看数值分不出来），所以电量来源必须显式指认 —— 设置页把所有
zone 连当前读数列成下拉框，数值在 0–100 的排在前面，你和手机显示的电量对一下选中
即可，保存的是 type 字符串：

```yaml
battery:
  charge_zone_type: "soc"
  capacity_mah: 4000
```

电流是 78 mA 一档的量化值，而且电池电流本身就抖（屏幕、射频突发、CPU 唤醒都能在
几十毫秒里甩几百 mA），所以充放电状态判定带了**一个量化步长的死区**：|电流| ≤ 78 mA
时不下结论，避免把噪声报成"放电中"。填了容量之后，概览页会用电量 × 容量 ÷ 电流估算
剩余续航，同样在电流低于一个步长时不给数。

零是这些指标的合法取值（空闲手机确实是 0% 和 0 B/s），所以采样里带了
`has_cpu` / `has_load` / `has_net` 三个标志位 —— 它们塞在结构体原有的对齐空隙里，
`Sample` 还是 112 字节，一天历史还是 3.08 MiB。概览页据此显示"不可读"而不是 0，
并在下面列出具体原因。

想直接看这台设备到底能读到什么：

```bash
./panel -diag
```

它会把每个数据源探两遍（间隔 1.2 秒），逐条报告可读性、是否在推进、是否正是
proot 那份假文件，最后列出所有 thermal zone 和 power_supply 节点。不需要密码，
也不用启动服务端。

**采样器会不会被某个数据源卡死。** 会 —— 而且发生过：`syscall.NetlinkRIB` 没有超时，
而 Android 上被 SELinux 丢弃的 netlink 请求**不返回错误、直接没有回复**，于是
`recvfrom` 永远等下去，采样器就此静默，页面上的数字停在最后一个样本上。现在：

- netlink 换成自己实现的版本，`SO_RCVTIMEO` 加整体 deadline，2 秒拿不到回复就报错
  往下一个数据源走。
- 采集跑在独立 goroutine 上，用容量 1 的 channel 串行化。ticker 不再被采集拖住，
  卡住时后续 tick 被丢弃并计数，连续丢 3 个就往日志打一次完整 goroutine 堆栈。
  Go 没法中断已经进内核的读，所以面板只能等 —— 但**卡住的调用一旦返回会自动恢复**，
  不需要重启。
- `/api/metrics/sources` 多了一行「采样器」：最新样本超过 5 个采样间隔没更新就报
  不可用，概览页会显示「采样停止」而不是让你盯着一个不动的数字猜。

## 解压支持哪些格式

文件列表里的压缩包会自动认出来（图标变成压缩包，操作栏多一个解压按钮）。点解压会问
目标路径：**路径相对文件根目录**，预填的是当前目录，**留空同样是解压到当前目录**。

| 格式 | 怎么解 |
|---|---|
| `.zip` | `archive/zip`。zip 的中央目录在文件末尾，需要随机读，所以先在目标目录落一个临时文件再解析，解完删掉 —— 不把整个包读进内存 |
| `.tar` / `.tar.gz` / `.tgz` / `.tar.bz2` / `.tbz` / `.tbz2` | `archive/tar` 套 `compress/gzip` 或 `compress/bzip2`，**全程流式**，不落临时文件 |
| `.gz` / `.bz2`（裹单个文件，不是 tar） | 解出一个文件，名字去掉压缩后缀 |
| `.xz` / `.7z` / `.rar` | **不支持**，后端明确拒绝，前端提示「该压缩格式暂不支持」 |

只用标准库是刻意的：`.xz` 和 `.7z` 的纯 Go 解码器都是第三方依赖，而这个项目的约束是
`CGO_ENABLED=0` 交叉编译加尽量少的依赖。要解这两种，在网页终端里用 Termux 自带的
`tar -xJf` / `7z` 更直接。

**解压出来的每一个条目都走文件管理器那两层路径校验**，所以压缩包里写着
`../../etc/passwd` 的条目会被拒绝（整个解压中止），指向 root 外的软链接条目也一样。
`internal/files/archive_test.go` 覆盖了这两类。目录不需要在包里有单独的条目 ——
`a/b/c/d.txt` 这种深路径会自动建父目录，同时每一层已存在的祖先都会解析软链接并复查
是否还在 root 内。

## 内存占用

实测（arm64，托管几个服务，空闲）：

| 组成 | 大小 |
|---|---|
| Go 运行时基线 | 8–12 MB |
| 24h 指标环形缓冲 | 3.08 MiB（`Sample` 恰好 112 字节 × 28800，零逐样本分配） |
| 每个服务的日志缓冲 | ≤ 256 KiB（同时按行数和字节数封顶） |
| 每个打开的终端 | ~100 KB，最多 4 个 |
| 嵌入的前端 | ~530 KB，文件页映射，内存紧张时可回收 |

**合计 RSS 约 20–30 MB。** 对照：uvicorn + FastAPI 约 60–90 MB，
PHP-FPM 开 5 个 worker 约 125–200 MB。

内存是和 Android 共享的，LMK 随时会来杀进程，所以启动脚本里设了
`GOMEMLIMIT=96MiB` —— 让 GC 在接近上限时更积极回收，而不是任由堆涨到活跃对象的
两倍。概览页底部会实时显示面板自己的 RSS、Go 堆和协程数。

`internal/metrics/sampler_test.go` 里有一个 `Sample` 结构体大小的断言。往里加一个
指针字段就会让一天的历史多花好几 MB，那个测试会拦住它。

## 安全

面板本质上是把 RCE 做成了 HTTP 服务（有网页终端就更是），所以：

- argon2id 密码哈希，服务端 session，cookie 带 `HttpOnly` + `SameSite=Strict`。
- 所有改状态的请求都要校验 CSRF token；登录失败 5 次开始指数退避锁定。
- WebSocket 终端只接受同源连接。
- 文件管理器做两层路径校验：先锚定在 `/` 做文本归一化（吃掉所有 `..`），
  再解析软链接并验证结果仍在 root 内。`internal/files/files_test.go` 覆盖了
  穿越和软链接逃逸两类攻击，`move_test.go` 覆盖了移动 / 复制两端的同类攻击
  （目标路径里的 `..`、把目录移进自己里面、往只读 root 写），
  `archive_test.go` 覆盖了压缩包里的穿越条目和"祖先目录是条逃出 root 的软链接"。
- 上传的文件名**保留客户端给的相对路径**（文件夹上传要靠它），所以 `..` 的拒绝挪到了
  面板自己这一层：`mime/multipart` 的 `Part.FileName()` 会按 RFC 7578 做
  `filepath.Base`，用它就丢了目录结构，所以读的是原始 `Content-Disposition`，
  再过 `files.SafeRel` 和 root 容器检查。
- CSP 不允许任何远程来源，所以没有引用外部字体或 CDN，断网也能用。
- Cookie **没有**设 `Secure`：面板走的是局域网明文 HTTP，设了就永远发不出去。
  这也是为什么**不要把它端口转发到公网**。真要外网访问，用 Tailscale
  （proot 里没有 `/dev/net/tun`，加 `--tun=userspace-networking`）。

## 改前端

前端是 Vue 3 + Vite + TypeScript + Tailwind v4 + shadcn-vue（new-york / neutral /
tabler 图标），和另一套自用前端项目共用同一套约定，`components.json` 也在，可以直接
`pnpm dlx shadcn-vue@latest add <component>` 继续加组件。

调 UI 时不用每次重新编译上传 —— 面板支持从磁盘读前端：

```bash
# 手机上：临时让面板读目录而不是内嵌副本
PANEL_WEB_DIR=/root/dist ./panel
```

或者更方便，在 PC 上跑 dev server 直连手机的 API：

```powershell
cd web
$env:PANEL_DEV_TARGET = "http://192.168.1.100:8080"
pnpm dev
```

Vite 的 proxy 配了 `ws: true`，所以终端的 WebSocket 在 dev 模式下也能用。

前端有两处逻辑是 Go 测试覆盖不到的：确认框把答案交回调用方，以及上传过程中的反馈。
这两条走浏览器检查：

```powershell
cd web; pnpm build; pnpm check:ui
```

它用 Node 起一个假 API + 静态服务，拿 headless Edge/Chrome 通过 CDP 真点一遍
「删除 → 确认」和「选文件上传」，断言请求确实发出去了、上传中的转圈出现又消失、
结束后列表重新拉取。找不到浏览器就跳过（`PANEL_BROWSER` 可以指定路径）。

**它拦的是一个真出现过的 bug**：`AlertDialogAction` 底层是 `DialogClose`，自带一个
关闭对话框的 click 处理器，而 Vue 会**先跑组件自己的处理器、再跑父组件传下来的**，
于是 `@click="settleConfirm(true)"` 永远晚于「关闭 → 当作取消 → resolve(false)」，
每次确认都被静默答成"否"—— 不发请求、前后端都不报错。所以 `ConfirmDialog` 的两个
按钮是普通 `Button`，答案和关闭在同一处，和 `PromptDialog` 一致。

## 已知限制

这些是环境决定的，代码解决不了：

- **绑不了 1024 以下端口** —— proot 里是假 root，没有 `CAP_NET_BIND_SERVICE`。
- **看不到别的进程** —— Android 的 `/proc` 有 hidepid 限制，只能看到自己 UID 的
  进程。所以服务列表只有面板托管的那些，没有 htop 那种全局视图。
- **系统负载读不到** —— proot 提供的 `/proc/loadavg` 是固定假值，没有替代来源。
  CPU 使用率不受影响，详见上面「指标的坑」。
- **读不到电池电量** —— `/sys/class/power_supply` 被 Android 拒绝。温度和电流能从
  thermal zone 拿到，电量需要在设置页指认一次。
- **不能重启手机、不能改网络配置** —— 需要 root。
- **`.xz` / `.7z` / `.rar` 解不了** —— 标准库没有解码器，加第三方依赖与"零依赖交叉编译"
  的取舍不划算。用网页终端里的 `tar -xJf` / `7z`。
- **上传文件夹要看浏览器** —— 靠的是 `<input webkitdirectory>`，桌面 Chrome / Edge /
  Firefox 都行，**Android 上的浏览器基本不支持**（会退化成选文件）。在手机上要传整个
  目录，用压缩包上传再解压。
- **运行中的服务不能编辑或删除** —— 配置文件和真在跑的命令必须一致，所以要先停止。
  这是刻意的，不是漏了。
