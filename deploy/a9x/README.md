# OPPO A9x 部署与验证

基于 [zhunpanc/termux-panel](https://github.com/zhunpanc/termux-panel/tree/8546b138f2f2fb86ebf80eebdf202830edf558de) 的 ARM64 版本。实机使用 Android 11、Magisk、Debian 13 chroot、Python 3 和用户级 Supervisor。无需安装 Termux。面板与项目以普通用户运行，终端具有该用户的权限。原有项目仍由原来的 Supervisor 管理，不会自动导入面板。

## 构建

Windows PowerShell 中用 Go 1.25 以上、Node.js 24 和 pnpm 11 在仓库根目录执行以下命令。

```powershell
pnpm --dir web install --frozen-lockfile
go test ./...
.\build.ps1 -Version 0.1.0-a9x.1
```

将生成的 `panel-linux-arm64` 和本目录的 `start-panel.py` 上传到 Debian 普通用户的 `~/termux-panel/`，将二进制命名为 `panel`。示例配置也放在此目录。请勿提交实际的 panel.yaml、SSH 密钥或密码。

## 挂载电池数据

只在手机 Android 端以 Root 做这一步。先检查脚本中的 Magisk BusyBox 路径和 Debian 根目录。脚本只绑定电池的 type、capacity、temp、status 四个文件，并以只读方式重新挂载。没有挂载整个 sysfs，也不写入充电开关。

1. 将 `battery-ro.sh` 放到 Android 的 `/data/adb/a9server/battery-ro`，归 root 所有，权限 0700。
2. 备份原有的 chroot 启动脚本。在进入私有挂载命名空间之后、执行 chroot 之前加入下一行。挂载失败时仍允许 SSH 启动。

```sh
/system/bin/sh /data/adb/a9server/battery-ro || echo "A9x: battery metrics unavailable" >&2
```

3. 下次启动服务时生效。已有运行实例时，也可在核对目标进程的根目录后，用 Magisk BusyBox 的 nsenter 在该实例的挂载命名空间执行同一脚本。随后重启面板以重新发现电池。

## 首次启动

在 Debian 中以运行项目的普通用户操作，确认 `/srv/projects` 存在且可写。先编辑 `panel.ini.example` 的副本，将 PANEL_IP 改为该手机的 Tailscale IPv4 地址。默认值仅支持本机访问。启动器会等指定地址可用后再启动 Web 服务，端口为 7431。

```sh
cd ~/termux-panel
chmod 700 panel
test -e panel.yaml || install -m 600 panel.yaml.example panel.yaml
./panel -set-password
PANEL_BATTERY_TEMP_UNIT=deciC ./panel -diag
mkdir -p ~/services ~/.services
cp -n panel.ini.example ~/services/panel.ini
```

实际编辑的文件为 `~/services/panel.ini`。用户级 Supervisor 需已设置正确的 HOME，并包含 `~/services/*.ini`。使用现有的 apps 包装命令或对应的 supervisorctl 命令加载配置。

```sh
apps reread
apps update panel
apps status
```

在能访问手机的设备上打开 `http://<手机 Tailscale IPv4>:7431/`，输入面板密码。通过“文件”管理项目目录，通过“服务”新建应用。避免同一个项目由两套进程管理器重复拉起。面板不应直接开放到公网。

## 验证和回退

- 在概览或设置中对照 Android 电池节点。实机 temp 为 317 时应显示 31.7°C，capacity 为 83 时应显示 83%。PANEL_BATTERY_TEMP_UNIT=deciC 指定十分之一摄氏度，避免低温时误判。未指定时沿用上游算法。
- 每 3 秒采样，历史保存在内存中，重启面板会清空历史。未挂载 CPU 温度与电流，相关指标可能不可读。
- 项目和面板设置分别保存在 `/srv/projects` 和 `~/termux-panel/panel.yaml`。后者含密码哈希及可能的服务环境变量，应单独妥善备份。
- 改密时先执行 `apps stop panel`，进入 `~/termux-panel` 执行 `./panel -set-password`，再执行 `apps start panel`。
- 停用时执行 `apps stop panel`，把 `~/services/panel.ini` 移到配置目录外，再执行 `apps reread` 和 `apps update panel`。按需移除启动脚本中的电池挂载调用，原有私有挂载随所属命名空间退出而释放。
