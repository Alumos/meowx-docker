#!/bin/bash
# 取上游发布的内核：scripts/fetch-core.sh <amd64|arm64> <输出路径>
# meowx-core 的 Release（CORE_TAG）里有编好的 meowx-core-linux-<架构>.gz（tags 与 build-core.sh 相同：
# with_gvisor,no_easytier,no_tailscale,no_zerotier），按同一个 Release 的 sha256sums.txt 校验；
# 先核对 CORE_TAG 正好指向 CORE_REF（两个都写在 build-core.sh 里）。缓存在 .cache/（MEOWX_CACHE 可改）。
# 任何一步不对就失败退出，build-rootfs.sh 会改用 build-core.sh 从源码编。
set -euo pipefail
GOARCH="${1:?amd64 | arm64}"
OUT="${2:?输出路径}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CORE_REPO="https://github.com/mmwx-group/meowx-core"
CORE_REF="${CORE_REF:-$(sed -n 's/^CORE_REF="${CORE_REF:-\(.*\)}"$/\1/p' "$ROOT/scripts/build-core.sh")}"
CORE_TAG="${CORE_TAG:-$(sed -n 's/^CORE_TAG="${CORE_TAG:-\(.*\)}"$/\1/p' "$ROOT/scripts/build-core.sh")}"
[ -n "$CORE_REF" ] && [ -n "$CORE_TAG" ] || { echo "build-core.sh 里读不到 CORE_REF / CORE_TAG" >&2; exit 1; }

# tag 指向的提交（附注 tag 取 ^{} 那行）
refs="$(git ls-remote "$CORE_REPO.git" "refs/tags/$CORE_TAG" "refs/tags/$CORE_TAG^{}")"
commit="$(printf '%s\n' "$refs" | awk '/\^\{\}$/{print $1; f=1} END{}' )"
[ -n "$commit" ] || commit="$(printf '%s\n' "$refs" | awk 'NR==1{print $1}')"
case "$commit" in
    "$CORE_REF"*) ;;
    *) echo "$CORE_TAG 指向 ${commit:-（没有这个 tag）}，不是 CORE_REF $CORE_REF" >&2; exit 1 ;;
esac

NAME="meowx-core-linux-$GOARCH.gz"
CACHE_DIR="${MEOWX_CACHE:-$ROOT/.cache}"
CACHE="$CACHE_DIR/meowx-core-$CORE_TAG-$GOARCH.gz"
BASE="$CORE_REPO/releases/download/$CORE_TAG"
mkdir -p "$CACHE_DIR" "$(dirname "$OUT")"
sha256() { sha256sum "$1" 2>/dev/null | cut -d' ' -f1 || shasum -a 256 "$1" | cut -d' ' -f1; }
WANT="$(curl -fsSL --retry 5 --retry-all-errors "$BASE/sha256sums.txt" | awk -v n="$NAME" '$2 == n || $2 == "*" n {print $1}')"
[ -n "$WANT" ] || { echo "$CORE_TAG 的 sha256sums.txt 里没有 $NAME" >&2; exit 1; }
if [ ! -f "$CACHE" ] || [ "$(sha256 "$CACHE")" != "$WANT" ]; then
    curl -fsSL --retry 5 --retry-all-errors -o "$CACHE.tmp" "$BASE/$NAME"
    GOT="$(sha256 "$CACHE.tmp")"
    [ "$GOT" = "$WANT" ] || { echo "sha256 不符：${NAME}（${GOT} ≠ ${WANT}）" >&2; rm -f "$CACHE.tmp"; exit 1; }
    mv "$CACHE.tmp" "$CACHE"
fi
gzip -dc "$CACHE" > "$OUT.tmp"
chmod 755 "$OUT.tmp"
mv "$OUT.tmp" "$OUT"
echo "${OUT}（上游发布 ${CORE_TAG} = ${CORE_REF}）"
