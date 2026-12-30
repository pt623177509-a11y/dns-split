#!/bin/bash
# 双击运行：停止 aone-dns-split，并只清除本工具写入的那组 DNS（弹出系统密码框提权）
set -e
DIR="$(cd "$(dirname "$0")" && pwd)"
STAGE=$(mktemp -d /private/tmp/aone-dns-split.XXXXXXXX)
trap 'rm -rf "$STAGE"' EXIT
cd "$DIR"

echo "== aone-dns-split 停止 =="
cp "$DIR/stop.sh" "$STAGE/"
CFG="$HOME/.config/aone-dns-split/pin.conf"

if OUT="$(osascript -e "do shell script \"CONFIG='$CFG' '$STAGE/stop.sh'\" with administrator privileges" 2>&1)"; then
  echo "$OUT"
  osascript -e 'display dialog "已停止，已恢复本工具改过的 DNS" buttons {"好"} with icon note' >/dev/null 2>&1
else
  echo "停止失败: $OUT"
  osascript -e 'display dialog "停止失败，请查看终端输出" buttons {"好"} with icon stop' >/dev/null 2>&1
  exit 1
fi
