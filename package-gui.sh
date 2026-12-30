#!/bin/bash
# 构建并打包 AOne DNS Split.app（用本机固定证书 Ignite Local Sign 签名，
# 同一 bundle id 下 designated requirement 固定，TCC「允许访问文稿目录」授权重建后仍有效）
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"

KC="$HOME/Library/Keychains/signing/ignite-sign.keychain-db"
if [ -f "$KC" ]; then
  security unlock-keychain -p 'ignite-local-sign' "$KC"
fi

cd "$DIR/gui"
# icon.svg 比 icon.png 新时重新渲染 1024 PNG
if [ -f icon.svg ] && { [ ! -f icon.png ] || [ icon.svg -nt icon.png ]; }; then
  tmp=$(mktemp -d)
  qlmanage -t -s 1024 -o "$tmp" icon.svg >/dev/null 2>&1
  cp "$tmp/icon.svg.png" icon.png
  rm -rf "$tmp"
fi
go build -trimpath -ldflags "-s -w" -o ../bin/aone-dns-split-gui .
go tool viva package --sign-identity "Ignite Local Sign" "$@"
echo "打包完成: $DIR/dist/AOne DNS Split.app"
