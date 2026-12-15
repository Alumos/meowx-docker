# MeowX Docker 版：控制服务 + 内核 + 官方 tailscale（静态程序，由 scripts/build-rootfs.sh 备好在 rootfs/）。
# 底子是 scratch + 几个 Alpine 包（同上游通用 Docker 版的做法）：喵窝在没有 nf_tables 的内核 / 用 legacy 的 Docker 上
# 要 iptables-legacy（动态链接，带着 musl 与几个库）；另有 CA 证书、时区数据、busybox（只为能 docker exec 进去看看）。
# 比直接 FROM alpine 少了 apk-tools、OpenSSL 库等运行时用不到的东西。只做 amd64，构建机就是 amd64。
FROM alpine:3.24 AS base
RUN set -eu; \
    mkdir -p /out/etc/apk; \
    cp -r /etc/apk/keys /etc/apk/repositories /out/etc/apk/; \
    apk add --root /out --initdb --no-scripts --no-cache \
        busybox iptables iptables-legacy ca-certificates-bundle tzdata; \
    chroot /out /bin/busybox --install -s; \
    rm -rf /out/etc/apk /out/lib/apk /out/var/cache/apk; \
    # /run：iptables-legacy 的锁文件 /run/xtables.lock 放这里（没有这个目录 legacy 直接报错）
    mkdir -p /out/data /out/tmp /out/run; chmod 1777 /out/tmp

FROM scratch
COPY --from=base /out/ /
COPY rootfs/ /
ENV PATH=/usr/sbin:/usr/bin:/sbin:/bin \
    MEOWX_DATA=/data \
    MEOWX_UI_PORT=7899 \
    MEOWX_PLATFORM=docker \
    TZ=Asia/Shanghai
VOLUME /data
EXPOSE 7890 7899
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/bin/meowx-agent"]
