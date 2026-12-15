# 模拟浏览器开网页：首次（不带缓存）与再次（带 If-None-Match）各拿一遍全部静态文件，数线上字节（不解压）
# 用法：pageload.py <端口> <网页目录> <次数>
import os, sys, http.client
port, web, rounds = int(sys.argv[1]), sys.argv[2], int(sys.argv[3])
paths = sorted("/" + os.path.relpath(os.path.join(r, f), web) for r, _, fs in os.walk(web) for f in fs if not f.startswith("LICENSE"))
paths = ["/" if p == "/index.html" else p for p in paths]
def load(etags):
    c = http.client.HTTPConnection("127.0.0.1", port)
    total = 0
    for p in paths:
        h = {"Accept-Encoding": "gzip, deflate, br"}
        if p in etags:
            h["If-None-Match"] = etags[p]
        c.request("GET", p, headers=h)
        r = c.getresponse()
        body = r.read()
        total += len(body) + sum(len(k) + len(v) + 4 for k, v in r.getheaders())
        if r.getheader("ETag"):
            etags[p] = r.getheader("ETag")
    c.close()
    return total
etags = {}
first = load(etags)
again = load(etags)
for _ in range(rounds):
    load(dict(etags))
print(f"{first} {again} {len(paths)}")
