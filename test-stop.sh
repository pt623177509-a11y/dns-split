#!/bin/bash
# 用假命令复现 launchd 异步退出；不需要 sudo，也不修改本机网络。
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export TEST_STATE="$work"
mkdir "$work/bin"
for cmd in launchctl networksetup sleep; do
  ln -s "$work/fake" "$work/bin/$cmd"
done
cat > "$work/fake" <<'EOF'
#!/bin/bash
set -euo pipefail
state=$TEST_STATE
case "${0##*/}:$1" in
  launchctl:disable) : ;;
  launchctl:bootout) : ;;
  launchctl:print)
    [ -f "$state/running" ] || exit 113
    if [ "${STUCK:-0}" = 0 ] && [ -f "$state/stopping" ]; then
      rm "$state/running"
      exit 113
    fi
    touch "$state/stopping"
    printf 'state = running\n'
    ;;
  networksetup:-listallnetworkservices) printf 'An asterisk denotes a disabled service.\nWi-Fi\n*USB LAN\nStatic DNS\n' ;;
  networksetup:-getdnsservers)
    case "$2" in
      'Wi-Fi'|'USB LAN') if [ -f "$state/$2" ]; then printf '223.5.5.5\n119.29.29.29\n114.114.114.114\n8.8.8.8\n'; else printf "There aren't any DNS Servers set on %s.\n" "$2"; fi ;;
      'Static DNS') printf '192.0.2.53\n' ;;
    esac ;;
  networksetup:-setdnsservers)
    svc=$2
    shift 2
    printf '%s' "$svc" >> "$state/changes"
    printf ' %s' "$@" >> "$state/changes"
    printf '\n' >> "$state/changes"
    if [ -f "$state/running" ] || [ "${FAIL_WRITE:-0}" = 1 ] || [ "$svc" = 'Static DNS' ]; then exit 1; fi
    rm -f "$state/$svc"
    ;;
  sleep:*) : ;;
  *) exit 2 ;;
esac
EOF
chmod +x "$work/fake"
# 将发布脚本固定的系统 PATH 替换为测试 PATH。
/usr/bin/sed '/^export PATH=/d' stop.sh > "$work/stop.sh"
export PATH="$work/bin:/usr/bin:/bin:/usr/sbin:/sbin"

reset() {
  rm -f "$work/stopping" "$work/changes"
  touch "$work/running" "$work/Wi-Fi" "$work/USB LAN"
}
reset
/bin/bash "$work/stop.sh" >/dev/null
if [ -f "$work/running" ] || [ -f "$work/Wi-Fi" ] || [ -f "$work/USB LAN" ] || grep -q '^Static DNS ' "$work/changes"; then
  printf '失败：没有等退出、清理残留，或误改了其他 DNS。\n' >&2
  exit 1
fi
reset
if STUCK=1 /bin/bash "$work/stop.sh" >/dev/null 2>&1 || [ -f "$work/changes" ]; then
  printf '失败：守护未退出时不应改 DNS 或报告成功。\n' >&2
  exit 1
fi
reset
if FAIL_WRITE=1 /bin/bash "$work/stop.sh" >/dev/null 2>&1; then
  printf '失败：写入 DNS 失败时不应报告成功。\n' >&2
  exit 1
fi
printf '停止回归测试通过\n'
