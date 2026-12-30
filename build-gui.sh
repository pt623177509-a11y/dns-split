#!/bin/bash
# 构建 Viva 可视化界面到 bin/aone-dns-split-gui
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
# 注意：Viva 在 macOS 上依赖 cgo，不能设 CGO_ENABLED=0

if ! command -v go >/dev/null 2>&1; then
  echo "找不到 go，请先安装/配置 PATH" >&2
  exit 1
fi

cd "$DIR/gui"
go build -trimpath -ldflags "-s -w" -o ../bin/aone-dns-split-gui .
echo "构建完成: $DIR/bin/aone-dns-split-gui"
