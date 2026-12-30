#!/bin/bash
# 构建二进制（无需 root）
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$DIR"

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export CGO_ENABLED=0

if ! command -v go >/dev/null 2>&1; then
  echo "找不到 go，请先安装/配置 PATH" >&2
  exit 1
fi

mkdir -p bin
go build -trimpath -ldflags "-s -w" -o bin/aone-dns-split .
echo "构建完成: $DIR/bin/aone-dns-split"
