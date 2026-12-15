#!/bin/bash
# 控制服务（内核不开）：agent.sh <工作目录> <标签> <meowx-agent> <网页目录> [环境变量…]
# 起来 20 秒 → 模拟开网页 200 次（每次全部静态文件，带 ETag）→ 再 10 秒
set -u
W=$1; LABEL=$2; AG=$3; WEB=$4; shift 4
. "$(dirname "$0")/lib.sh"
D=$W/agent-$(echo "$LABEL" | tr -c 'A-Za-z0-9' _); rm -rf "$D"; mkdir -p "$D"
env MEOWX_DATA="$D" MEOWX_CORE=/bin/false MEOWX_TAILSCALE_DIR=/nonexistent MEOWX_UI_PORT=17899 "$@" "$AG" > "$D/log" 2>&1 &
P=$!
until curl -s -o /dev/null http://127.0.0.1:17899/api/status; do sleep 0.05; done
sleep 20
R0=$(rss_mb $P); C0=$(cpu_s $P)
read FIRST AGAIN N < <(python3 "$(dirname "$0")/pageload.py" 17899 "$WEB" 200)
C1=$(cpu_s $P)
sleep 10
R1=$(rss_mb $P); H=$(hwm_mb $P)
kill $P; wait $P 2>/dev/null
printf '| %s | `%s` | **%s** | %s | %s | %s 个文件：首次 %s KB，再次 **%s KB** | %s |\n' "$LABEL" "${*:-（无）}" "$R0" "$R1" "$H" "$N" "$((FIRST/1024))" "$(awk -v a=$AGAIN 'BEGIN{printf "%.1f", a/1024}')" "$(sub "$C1" "$C0")"
