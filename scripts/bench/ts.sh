#!/bin/bash
# tailscaled（没登录，用户态网络，不碰宿主网卡）：ts.sh <工作目录> <标签> <tailscaled> [环境变量…]
set -u
W=$1; LABEL=$2; TS=$3; shift 3
. "$(dirname "$0")/lib.sh"
D=$W/ts-$(echo "$LABEL" | tr -c 'A-Za-z0-9' _); rm -rf "$D"; mkdir -p "$D"
env TS_NO_LOGS_NO_SUPPORT=true "$@" "$TS" --tun=userspace-networking --state=mem: --statedir="$D" --socket="$D/ts.sock" --port=0 > "$D/log" 2>&1 &
P=$!
sleep 45
R=$(rss_mb $P); C=$(cpu_s $P); H=$(hwm_mb $P)
kill $P; wait $P 2>/dev/null
printf '| %s | `%s` | **%s** | %s | %s |\n' "$LABEL" "${*:-（无）}" "$R" "$H" "$C"
