#!/bin/bash
# 双击运行：构建并启动 aone-dns-split（弹出系统密码框提权）
# 用户态：构建 + 准备内网列表 + 拷贝到 /tmp 暂存（root 进程受 TCC 限制不能读 ~/Documents）
set -e
DIR="$(cd "$(dirname "$0")" && pwd)"
STAGE=$(mktemp -d /private/tmp/aone-dns-split.XXXXXXXX)
trap 'rm -rf "$STAGE"' EXIT
cd "$DIR"

echo "== aone-dns-split 启动 =="
if ! ./build.sh; then
  osascript -e 'display dialog "构建失败，请查看终端输出" buttons {"好"} with icon stop' >/dev/null 2>&1
  exit 1
fi
mkdir -p "$STAGE/bin"
cp "$DIR/install.sh" "$DIR/stop.sh" "$STAGE/"
cp "$DIR/bin/aone-dns-split" "$STAGE/bin/"

if OUT="$(osascript -e "do shell script \"PROJECT_DIR='$DIR' '$STAGE/install.sh'\" with administrator privileges" 2>&1)"; then
  echo "$OUT"
  osascript -e 'display dialog "已启动。系统 DNS 已固定为 114.114.114.114 / 8.8.8.8" buttons {"好"} with icon note' >/dev/null 2>&1
else
  echo "启动失败: $OUT"
  osascript -e 'display dialog "启动失败，请查看终端输出" buttons {"好"} with icon stop' >/dev/null 2>&1
  exit 1
fi
