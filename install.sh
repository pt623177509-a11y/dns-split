#!/bin/bash
# 安装并启动「把系统 DNS 固定为 114.114.114.114 + 8.8.8.8」的守护进程（需 root）
set -euo pipefail
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
export LC_ALL=C
DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="${PROJECT_DIR:-$DIR}"

LABEL="com.pangtao.dns-split"
BIN_SRC="$DIR/bin/aone-dns-split"
[ -x "$BIN_SRC" ] || BIN_SRC="$PROJECT_DIR/bin/aone-dns-split"
BIN_DEST="/usr/local/libexec/aone-dns-split"
PLIST_DEST="/Library/LaunchDaemons/$LABEL.plist"
LOG="/var/log/aone-dns-split.log"

# 从 PROJECT_DIR(/Users/<name>/...) 推出用户主目录，固定列表配置放那里（归用户所有，App 可改）
USER_HOME="$(printf '%s' "$PROJECT_DIR" | sed -n 's#^\(/Users/[^/]*\).*#\1#p')"
[ -n "$USER_HOME" ] || USER_HOME="$HOME"
CFG_FILE="$USER_HOME/.config/aone-dns-split/pin.conf"
INTERVAL_FILE="$USER_HOME/.config/aone-dns-split/interval.conf"
EXPECT_FIRST=$(if [ -r "$CFG_FILE" ]; then sed 's/#.*//' "$CFG_FILE" | tr '\n,' '  ' | awk '{print $1}'; fi)
[ -n "$EXPECT_FIRST" ] || EXPECT_FIRST="223.5.5.5"

if [ ! -x "$BIN_SRC" ]; then
  printf '二进制不存在: %s\n' "$BIN_SRC" >&2
  exit 1
fi

# ---- 二进制 ----
mkdir -p /usr/local/libexec /var/log
install -m 755 -o root -g wheel "$BIN_SRC" "$BIN_DEST"

# ---- LaunchDaemon ----
cat > "$PLIST_DEST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>$LABEL</string>
    <key>ProgramArguments</key>
    <array>
        <string>$BIN_DEST</string>
        <string>-config</string>
        <string>$CFG_FILE</string>
        <string>-interval-config</string>
        <string>$INTERVAL_FILE</string>
        <string>-log</string>
        <string>$LOG</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ThrottleInterval</key>
    <integer>5</integer>
    <key>StandardOutPath</key>
    <string>/var/log/aone-dns-split.stderr.log</string>
    <key>StandardErrorPath</key>
    <string>/var/log/aone-dns-split.stderr.log</string>
</dict>
</plist>
EOF
chown root:wheel "$PLIST_DEST"
chmod 644 "$PLIST_DEST"

# 重新加载：先卸载并等旧任务彻底消失再 bootstrap（否则 launchctl 会报 5: Input/output error）
launchctl bootout "system/$LABEL" >/dev/null 2>&1 || true
for _ in $(seq 1 30); do
  launchctl print "system/$LABEL" >/dev/null 2>&1 || break
  sleep 0.3
done
launchctl enable "system/$LABEL" >/dev/null 2>&1 || true
LOADED=0
for _ in 1 2 3 4 5; do
  if launchctl bootstrap system "$PLIST_DEST" 2>/dev/null; then
    LOADED=1
    break
  fi
  sleep 1
  launchctl bootout "system/$LABEL" >/dev/null 2>&1 || true
done
if [ "$LOADED" -ne 1 ]; then
  if launchctl load -w "$PLIST_DEST" 2>/dev/null; then
    LOADED=1
  fi
fi

# 等守护进程把 DNS 固定好，并确认系统解析真的可用。
for ((i=0; i<16; i++)); do
  if launchctl print "system/$LABEL" >/dev/null 2>&1 &&
     effective=$(scutil --dns) &&
     grep -Eq "^[[:space:]]*nameserver\[0\][[:space:]]*:[[:space:]]*${EXPECT_FIRST}[[:space:]]*$" <<< "$effective" &&
     answer=$(/usr/bin/dig +time=2 +tries=1 +short example.com A) &&
     grep -Eq '^([0-9]{1,3}\.){3}[0-9]{1,3}$' <<< "$answer"; then
    printf '已安装并启动 (%s)，系统 DNS 首项为 %s\n' "$LABEL" "$EXPECT_FIRST"
    exit 0
  fi
  sleep 0.5
done

printf '未通过 DNS 检查，正在停止服务并恢复原 DNS；请查看 %s。\n' "$LOG" >&2
if [ -x "$DIR/stop.sh" ]; then
  "$DIR/stop.sh" >&2 || true
else
  printf '未找到 stop.sh，请用 App 的「停止服务」清理。\n' >&2
fi
exit 1
