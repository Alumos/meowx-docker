#!/bin/bash
# 内核：core.sh <工作目录> <标签> <内核程序> [环境变量…]，输出一行 Markdown
# 启动 → 空闲 30 秒 → 吞吐（16 并发经代理下 200 × 16MB）→ 静置 20 秒 → 400 条慢连接（每条限速 64KB/s，15 秒）→ 静置 20 秒
set -u
W=$1; LABEL=$2; CORE=$3; shift 3
. "$(dirname "$0")/lib.sh"
H=$W/home-$(echo "$LABEL" | tr -c 'A-Za-z0-9' _)
rm -rf "$H"; mkdir -p "$H"; cp "$W"/geo/* "$H/"
python3 "$(dirname "$0")/gen.py" "$H"
serve_blob "$W"
T0=$(now)
env "$@" "$CORE" -d "$H" -f "$H/config.yaml" > "$H/core.log" 2>&1 &
P=$!
until curl -s -o /dev/null -H 'Authorization: Bearer bench' http://127.0.0.1:19090/version; do
    sleep 0.02; kill -0 $P 2>/dev/null || { echo "| $LABEL | 内核没起来：$(tail -3 "$H/core.log" | tr '\n' ' ') |"; exit 1; }
done
START=$(sub "$(now)" "$T0")
sleep 30
IDLE_RSS=$(rss_mb $P); IDLE_CPU=$(cpu_s $P)
trace_rss $P "$H/rss1" & TR=$!
L0=$(now)
seq 200 | xargs -P 16 -I{} curl -s -o /dev/null -x http://127.0.0.1:17890 http://127.0.0.1:18080/blob
L1=$(now)
LOAD_CPU=$(sub "$(cpu_s $P)" "$IDLE_CPU"); kill $TR 2>/dev/null; LOAD_PEAK=$(peak_of "$H/rss1")
GB=3.125
sleep 20
SETTLE=$(rss_mb $P)
trace_rss $P "$H/rss2" & TR=$!
C0=$(cpu_s $P)
seq 400 | xargs -P 400 -I{} curl -s -o /dev/null --max-time 15 --limit-rate 64k -x http://127.0.0.1:17890 http://127.0.0.1:18080/blob
CONN_CPU=$(sub "$(cpu_s $P)" "$C0"); kill $TR 2>/dev/null; CONN_PEAK=$(peak_of "$H/rss2")
sleep 20
FINAL=$(rss_mb $P); HWM=$(hwm_mb $P)
kill $P; wait $P 2>/dev/null
ENVS="${*:-（无）}"
printf '| %s | `%s` | %.2fs | **%s** | %s | %s (%.2f s/GB, %.1fs) | %s | **%s** (CPU %s) | %s | %s |\n' \
    "$LABEL" "$ENVS" "$START" "$IDLE_RSS" "$IDLE_CPU" "$LOAD_CPU" "$(awk -v a="$LOAD_CPU" -v g=$GB 'BEGIN{print a/g}')" "$(sub "$L1" "$L0")" \
    "$LOAD_PEAK" "$CONN_PEAK" "$CONN_CPU" "$FINAL" "$HWM"
