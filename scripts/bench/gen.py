# 合成一份「机场规模」的运行配置：300 节点、7 个组（含 url-test）、3000 条域名规则 + GEOSITE / GEOIP。
# 全部只绑 127.0.0.1；节点指向 127.0.0.1 上没人听的端口（测速立刻被拒，不出本机）。用法：gen.py <内核数据目录>
import sys
home = sys.argv[1]
regions = ["香港", "日本", "新加坡", "美国", "台湾", "韩国"]
L = ["mixed-port: 17890", "bind-address: 127.0.0.1", "allow-lan: false", "mode: rule", "log-level: warning",
     "ipv6: false", "external-controller: 127.0.0.1:19090", "secret: bench", "unified-delay: true",
     "geodata-mode: false", "geo-auto-update: false",
     "profile: {store-selected: true, store-fake-ip: true}",
     "dns:", "  enable: true", "  listen: 127.0.0.1:11053", "  ipv6: false", "  enhanced-mode: fake-ip",
     "  fake-ip-range: 198.18.0.1/16", "  default-nameserver: [127.0.0.1:1]", "  nameserver: [127.0.0.1:1]",
     "proxies:"]
names = []
for i in range(300):
    r = regions[i % len(regions)]
    n = f"{r} {i:03d} | IEPL"
    names.append((r, n))
    L.append(f'  - {{name: "{n}", type: ss, server: 127.0.0.1, port: {20000 + i}, cipher: aes-128-gcm, password: bench{i}, udp: true}}')
L.append("proxy-groups:")
L.append("  - {name: 节点选择, type: select, proxies: [自动选择, " + ", ".join(f"{r}节点" for r in regions) + ", DIRECT]}")
L.append("  - {name: 自动选择, type: url-test, url: 'http://127.0.0.1:1/generate_204', interval: 300, tolerance: 50, proxies: [" + ", ".join(f'"{n}"' for _, n in names) + "]}")
for r in regions:
    L.append(f"  - {{name: {r}节点, type: url-test, url: 'http://127.0.0.1:1/generate_204', interval: 300, proxies: [" + ", ".join(f'"{n}"' for rr, n in names if rr == r) + "]}")
L.append("rules:")
L.append("  - DOMAIN-SUFFIX,localhost,DIRECT")
L.append("  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve")
for i in range(3000):
    L.append(f"  - DOMAIN-SUFFIX,site{i}.example{i % 50}.com,{'DIRECT' if i % 3 == 0 else '节点选择'}")
L += ["  - GEOSITE,category-ads-all,REJECT", "  - GEOSITE,google,节点选择", "  - GEOSITE,github,节点选择",
      "  - GEOSITE,cn,DIRECT", "  - GEOIP,LAN,DIRECT,no-resolve", "  - GEOIP,CN,DIRECT", "  - MATCH,节点选择"]
open(f"{home}/config.yaml", "w").write("\n".join(L) + "\n")
