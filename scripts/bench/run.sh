#!/bin/bash
# 资源占用基准（只在 Linux 上，只用 127.0.0.1）：run.sh <工作目录>
# 工作目录里要有：bin/{core,agent-old,agent-new}、geo/、web-old/、web-new/。输出 Markdown。
#   内核：合成订阅（gen.py）→ 空闲 20 秒 → 经代理下 1.5GB → 200 条慢连接 10 秒；基线与 CORE_ENV（如 "GOGC=50"）各一遍
#   控制服务：旧 / 新各起一遍，模拟开网页（pageload.py：首次 + 带 ETag 再开 100 次）
set -u
W=$(cd "$1" && pwd); S=$(cd "$(dirname "$0")" && pwd)
CLK=$(getconf CLK_TCK)
rss() { awk '/^VmRSS:/{printf "%.1f", $2/1024}' /proc/$1/status; }
hwm() { awk '/^VmHWM:/{printf "%.1f", $2/1024}' /proc/$1/status; }
cpu() { awk -v c=$CLK '{printf "%.2f", ($14+$15)/c}' /proc/$1/stat; }
minus() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%.2f", a-b}'; }
log() { echo "[$(date +%T)] $*" >&2; }

# 本机文件服务：输出全部丢掉、整个后台，结束时收掉（不然它占着输出管道，tee 等不到结尾）
mkdir -p "$W/www"; head -c 16777216 /dev/urandom > "$W/www/blob"
python3 -m http.server 18080 --bind 127.0.0.1 --directory "$W/www" >/dev/null 2>&1 </dev/null &
HTTP=$!
trap 'kill $HTTP 2>/dev/null' EXIT
until curl -s -o /dev/null -r 0-0 http://127.0.0.1:18080/blob; do sleep 0.1; done

core() { # core <标签> [环境变量…]
    local label=$1; shift
    local h=$W/core-$RANDOM; mkdir -p "$h"; cp "$W"/geo/* "$h/"; python3 "$S/gen.py" "$h"
    log "内核 $label：启动"
    env "$@" "$W/bin/core" -d "$h" -f "$h/config.yaml" >"$h/log" 2>&1 </dev/null &
    local p=$!
    for _ in $(seq 300); do curl -s -o /dev/null -H 'Authorization: Bearer bench' http://127.0.0.1:19090/version && break; sleep 0.1; done
    sleep 20; local idle=$(rss $p) c0=$(cpu $p)
    log "内核 $label：吞吐"
    seq 100 | timeout 120 xargs -P 16 -I{} curl -s -o /dev/null -x http://127.0.0.1:17890 http://127.0.0.1:18080/blob
    local c1=$(cpu $p) load=$(rss $p)
    log "内核 $label：200 条慢连接"
    seq 200 | timeout 30 xargs -P 200 -I{} curl -s -o /dev/null --max-time 10 --limit-rate 64k -x http://127.0.0.1:17890 http://127.0.0.1:18080/blob
    local c2=$(cpu $p) conn=$(rss $p) peak=$(hwm $p)
    kill $p; wait $p 2>/dev/null
    printf '| %s | `%s` | **%s** | %s | %s | %s | %s | %s |\n' "$label" "${*:-（无）}" "$idle" "$(minus $c1 $c0)" "$load" "$conn" "$(minus $c2 $c1)" "$peak"
}

agent() { # agent <标签> <程序> <网页目录>
    local d=$W/agent-$RANDOM; mkdir -p "$d"
    log "控制服务 $1"
    MEOWX_DATA="$d" MEOWX_CORE=/bin/false MEOWX_TAILSCALE_DIR=/nonexistent MEOWX_UI_PORT=17899 "$2" >"$d/log" 2>&1 </dev/null &
    local p=$!
    for _ in $(seq 100); do curl -s -o /dev/null http://127.0.0.1:17899/api/status && break; sleep 0.1; done
    sleep 10; local idle=$(rss $p) c0=$(cpu $p)
    read first again n < <(timeout 60 python3 "$S/pageload.py" 17899 "$3" 100)
    local c1=$(cpu $p) after=$(rss $p)
    kill $p; wait $p 2>/dev/null
    printf '| %s | **%s** | %s | %s 个文件：首次 %s KB，再次 **%s KB** | %s |\n' "$1" "$idle" "$after" "$n" "$((first / 1024))" "$(awk -v a=$again 'BEGIN{printf "%.1f", a/1024}')" "$(minus $c1 $c0)"
}

echo "## 内核（合成订阅：300 节点 / 3000 条规则 + GEOSITE / GEOIP）· $(nproc) 核 $(uname -r)"
echo
echo '| 方案 | 环境变量 | 空闲 RSS (MB) | 吞吐 1.5GB 的 CPU 秒 | 吞吐后 RSS | 200 条连接时 RSS | 200 条连接的 CPU 秒 | 峰值 (HWM) |'
echo '|---|---|---|---|---|---|---|---|'
core "基线"
[ -n "${CORE_ENV:-}" ] && core "对照" $CORE_ENV
echo
echo "## 控制服务（模拟开网页：首次 + 带 ETag 再开 100 次）"
echo
echo '| 版本 | 空闲 RSS (MB) | 开网页后 RSS | 线上字节 | 100 次的 CPU 秒 |'
echo '|---|---|---|---|---|'
agent "旧（main）" "$W/bin/agent-old" "$W/web-old"
agent "新" "$W/bin/agent-new" "$W/web-new"
