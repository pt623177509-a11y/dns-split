#!/bin/bash
# 停止自己的 LaunchDaemon，只清除「恰好等于本工具固定的那组 DNS」的网络服务配置。
# 固定列表来源：环境变量 PIN > CONFIG 文件 > 内置默认列表（与守护进程默认一致）。
set -euo pipefail
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
export LC_ALL=C

LABEL="com.pangtao.dns-split"
DEFAULT_PIN="223.5.5.5,119.29.29.29,114.114.114.114,8.8.8.8"

pin_text=""
if [ -n "${PIN:-}" ]; then
  pin_text="$PIN"
elif [ -n "${CONFIG:-}" ] && [ -r "$CONFIG" ]; then
  pin_text=$(sed 's/#.*//' "$CONFIG" | tr '\n' ' ')
else
  pin_text="$DEFAULT_PIN"
fi
pins=()
for tok in $(printf '%s' "$pin_text" | tr ',' ' '); do
  [ -n "$tok" ] && pins+=("$tok")
done
if [ "${#pins[@]}" -eq 0 ]; then
  for tok in $(printf '%s' "$DEFAULT_PIN" | tr ',' ' '); do pins+=("$tok"); done
fi

launchctl disable "system/$LABEL"
# 任务已卸载时 bootout 也会报错，以下以实际退出状态为准。
bootout_message=$(launchctl bootout "system/$LABEL" 2>&1) || true
stopped=0
for ((i=0; i<40; i++)); do
  if status=$(launchctl print "system/$LABEL" 2>&1); then
    sleep 0.25
  elif [ "$?" -eq 113 ] || [[ "$status" == *"Could not find service"* ]]; then
    stopped=1
    break
  else
    printf '无法确认守护进程已退出：%s\n' "$status" >&2
    exit 1
  fi
done
if [ "$stopped" -ne 1 ]; then
  printf '守护进程尚未退出，未改 DNS。%s\n' "$bootout_message" >&2
  exit 1
fi

# 当前 DNS 恰好等于固定列表（顺序不限、无重复）才算本工具写入。
is_ours() {
  local s n=0 p found
  while IFS= read -r s; do
    [ -n "$s" ] || continue
    n=$((n+1))
    found=0
    for p in "${pins[@]}"; do
      if [ "$s" = "$p" ]; then found=1; break; fi
    done
    [ "$found" -eq 1 ] || return 1
  done <<< "$1"
  [ "$n" -eq "${#pins[@]}" ]
}

# 已禁用的网络服务也可能有历史残留，将列表前导 * 去掉后再查询。
services=$(networksetup -listallnetworkservices)
failed=0
while IFS= read -r service; do
  service=${service#\*}
  [ -n "$service" ] || continue
  if ! current=$(networksetup -getdnsservers "$service"); then
    printf '无法读取 DNS：%s\n' "$service" >&2
    failed=1
    continue
  fi
  is_ours "$current" || continue
  if ! networksetup -setdnsservers "$service" Empty ||
     ! after=$(networksetup -getdnsservers "$service") ||
     is_ours "$after"; then
    printf '未能清除 %s 上本工具写入的 DNS\n' "$service" >&2
    failed=1
  fi
done <<< "$(printf '%s\n' "$services" | tail -n +2)"
[ "$failed" -eq 0 ] || exit 1

printf '已停止，已恢复本工具改过的 DNS。\n'
