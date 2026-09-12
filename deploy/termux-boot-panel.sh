#!/data/data/com.termux/files/usr/bin/sh
#
# Termux:Boot 启动脚本
# 放到 ~/.termux/boot/ 下（需要先装 Termux:Boot 插件并至少手动打开一次）。
#
# 做三件事：拿唤醒锁、进 proot、启动面板。
# 唤醒锁同时保住 CPU 和 WifiLock —— 这是让手机息屏后 WiFi 不断的关键一步。

set -eu

PANEL_HOME=/root                  # proot 内面板所在目录
DISTRO=ubuntu                     # proot-distro 的发行版名
LOG=/data/data/com.termux/files/home/panel-boot.log

termux-wake-lock

# 两份日志，因为它们在不同的文件系统里，找起来的难度不一样：
#   $LOG 在 Termux 侧（proot 外面），收的是 proot-distro 自己的输出加面板的 stderr。
#     从 proot 里面看不到它 —— 在 proot 里 ~ 是 /root，不是 Termux 的家目录。
#   -log 写的是 /root/panel.log，在 proot 内面板旁边，进 proot 后直接 cat 就能看。
#     采集卡住时的 goroutine 堆栈会打到这里。
#
# GOMEMLIMIT 让 Go 的 GC 在接近上限时更积极回收，而不是任由 RSS 涨到
# 堆的两倍。这台机器的内存是和 Android 共享的，给它一个明确的天花板。
exec proot-distro login "$DISTRO" --shared-tmp -- /bin/sh -lc "
  cd '$PANEL_HOME' &&
  GOMEMLIMIT=96MiB ./panel -config '$PANEL_HOME/panel.yaml' -log '$PANEL_HOME/panel.log'
" >> "$LOG" 2>&1
