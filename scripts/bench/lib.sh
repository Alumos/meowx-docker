# 基准的公共函数（只在 Linux 上用：读 /proc）。被 core.sh / ts.sh / agent.sh source
CLK=$(getconf CLK_TCK)
now() { date +%s.%N; }
rss_mb() { awk '/^VmRSS:/{printf "%.1f", $2/1024}' /proc/$1/status; }
hwm_mb() { awk '/^VmHWM:/{printf "%.1f", $2/1024}' /proc/$1/status; }
cpu_s() { awk -v c=$CLK '{printf "%.2f", ($14+$15)/c}' /proc/$1/stat; }
sub() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%.2f", a-b}'; }
# 每 0.2 秒记一次 RSS，后台跑；peak_of <文件> 取最大
trace_rss() { while kill -0 $1 2>/dev/null; do rss_mb $1 2>/dev/null; echo; sleep 0.2; done > "$2"; }
peak_of() { sort -n "$1" | tail -1; }
# 本机文件服务（127.0.0.1:18080，blob 16MB）
serve_blob() {
    local d="$1"
    [ -f "$d/www/blob" ] || { mkdir -p "$d/www"; head -c 16777216 /dev/urandom > "$d/www/blob"; }
    pgrep -f 'http.server 18080' >/dev/null || (cd "$d/www" && nohup python3 -m http.server 18080 --bind 127.0.0.1 >/dev/null 2>&1 &)
    until curl -s -o /dev/null http://127.0.0.1:18080/blob -r 0-0; do sleep 0.1; done
}
