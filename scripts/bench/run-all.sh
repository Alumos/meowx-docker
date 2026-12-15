#!/bin/bash
# 全部对照：run-all.sh <工作目录>（里面要有 bin/{core-std,core-lowmem,tailscaled,agent-old,agent-new}、geo/、web-old/、web-new/）
# 输出 Markdown（Actions 里接到 $GITHUB_STEP_SUMMARY）。只在 127.0.0.1 上跑，不碰宿主网卡。
set -u
W=$(cd "$1" && pwd); B=$W/bin; S=$(cd "$(dirname "$0")" && pwd)
echo "## 内核 meowx-core（合成订阅：300 节点 / 7 组 / 3000 条域名规则 + GEOSITE / GEOIP）"
echo
echo "$(nproc) 核 · $(awk '/MemTotal/{printf "%.1f GB", $2/1048576}' /proc/meminfo) · $(uname -r)"
echo
echo '| 方案 | 环境变量 | 启动 | 空闲 RSS (MB) | 空闲 CPU (s/30s) | 吞吐 3.1GB 的 CPU 秒 | 吞吐时 RSS 峰值 | 400 条慢连接 RSS 峰值 | 回落后 RSS | 全程峰值 (HWM) |'
echo '|---|---|---|---|---|---|---|---|---|---|'
"$S/core.sh" "$W" "A 基线（现在线上）" "$B/core-std"
"$S/core.sh" "$W" "B GOGC=50" "$B/core-std" GOGC=50
"$S/core.sh" "$W" "C 软上限 96MiB" "$B/core-std" GOMEMLIMIT=96MiB
"$S/core.sh" "$W" "D with_low_memory" "$B/core-lowmem"
"$S/core.sh" "$W" "E B+C（拟定缺省）" "$B/core-std" GOGC=50 GOMEMLIMIT=96MiB
"$S/core.sh" "$W" "F D+E" "$B/core-lowmem" GOGC=50 GOMEMLIMIT=96MiB
"$S/core.sh" "$W" "G 激进 GOGC=30 64MiB" "$B/core-std" GOGC=30 GOMEMLIMIT=64MiB
echo
echo "## tailscaled（没登录、用户态网络，只看常驻底子）"
echo
echo '| 方案 | 环境变量 | 45 秒时 RSS (MB) | 峰值 (HWM) | CPU (s) |'
echo '|---|---|---|---|---|'
"$S/ts.sh" "$W" "基线" "$B/tailscaled"
"$S/ts.sh" "$W" "GOGC=50 48MiB" "$B/tailscaled" GOGC=50 GOMEMLIMIT=48MiB
echo
echo "## 控制服务 meowx-agent（网页开 200 次，每次全部静态文件，浏览器带 ETag）"
echo
echo '| 版本 | 环境变量 | 空闲 RSS (MB) | 开网页后 RSS | 峰值 (HWM) | 线上字节 | 200 次的 CPU 秒 |'
echo '|---|---|---|---|---|---|---|'
"$S/agent.sh" "$W" "旧（main）" "$B/agent-old" "$W/web-old"
"$S/agent.sh" "$W" "新" "$B/agent-new" "$W/web-new"
"$S/agent.sh" "$W" "新，不调 GC" "$B/agent-new" "$W/web-new" MEOWX_AGENT_GOGC=100 MEOWX_AGENT_GOMEMLIMIT=off
