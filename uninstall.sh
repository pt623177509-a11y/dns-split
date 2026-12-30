#!/bin/bash
# 完全卸载（停止 + 恢复 DNS + 删除二进制/plist/日志/配置）
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"

if [ "$(id -u)" -ne 0 ]; then
  echo "请用 sudo 运行: sudo $0" >&2
  exit 1
fi

"$DIR/stop.sh"

LABEL="com.pangtao.dns-split"
rm -f "/Library/LaunchDaemons/$LABEL.plist" \
      "/usr/local/libexec/aone-dns-split" \
      "/var/log/aone-dns-split.log" \
      "/var/log/aone-dns-split.stderr.log"
rm -rf "/usr/local/etc/aone-dns-split"

echo "已完全卸载"
