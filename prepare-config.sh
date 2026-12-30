#!/bin/bash
# 用户态（非 root）准备内网列表配置：
#   主文件: ~/.config/aone-dns-split/internal.list （归你所有，可编辑，root 守护进程可读）
#   项目目录里的 internal.list 变成指向它的软链接（root 进程受 TCC 限制不能碰 ~/Documents，
#   所以软链接只能在这里、用户态完成）
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
LIVE_DIR="$HOME/.config/aone-dns-split"
LIVE="$LIVE_DIR/internal.list"

mkdir -p "$LIVE_DIR"

if [ -L "$DIR/internal.list" ]; then
  # 已链接：保持主文件现状（可能已被编辑），丢了才从默认模板恢复
  if [ ! -f "$LIVE" ]; then
    cp "$DIR/internal.list.default" "$LIVE"
  fi
else
  # 还是普通文件：以它为准写入主文件，然后把项目里的文件换成软链接
  if [ ! -f "$DIR/internal.list" ]; then
    echo "缺少 internal.list" >&2
    exit 1
  fi
  cp -L "$DIR/internal.list" "$LIVE"
  rm -f "$DIR/internal.list"
  ln -s "$LIVE" "$DIR/internal.list"
fi

chmod 644 "$LIVE"
echo "内网列表: $LIVE"
