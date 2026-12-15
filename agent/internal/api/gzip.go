package api

import (
	"bufio"
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"sync"
)

// 接口回包（含经 /api/core/ 转的内核接口：节点表 /proxies、连接表 /connections 等，大订阅时几百 KB、页面开着就每几秒拿一次）
// 按需压缩：客户端说支持 gzip、回的是 JSON / 文本、头 1KB 写满才开始压（小回包原样发，不白花 CPU）。压缩级用最快的一档：
// NAS 的 CPU 比局域网带宽金贵，JSON 用最快档也有 5～10 倍。已经带 Content-Encoding 的（预压好的静态文件）、
// 升级成 WebSocket 的、HEAD 不碰。逐次 Flush 照样往下刷（流式接口不会被憋住）。

const gzipMin = 1024

var gzPool = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return zw
}}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.finish()
		next.ServeHTTP(gw, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	status  int
	buf     []byte // 还没决定压不压时攒着的头一段
	decided bool
	zw      *gzip.Writer
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.status == 0 {
		g.status = code
	}
	// 1xx / 没有正文的状态码：直接发，不压
	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified {
		g.decided = true
		g.ResponseWriter.WriteHeader(code)
	}
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.status == 0 {
		g.status = http.StatusOK
	}
	if g.decided {
		if g.zw != nil {
			return g.zw.Write(p)
		}
		return g.ResponseWriter.Write(p)
	}
	g.buf = append(g.buf, p...)
	if len(g.buf) >= gzipMin {
		if err := g.decide(true); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// decide：big = 已经够大。不压时把攒着的原样发出去
func (g *gzipWriter) decide(big bool) error {
	g.decided = true
	h := g.Header()
	if big && h.Get("Content-Encoding") == "" && compressible(h.Get("Content-Type")) {
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		g.zw = gzPool.Get().(*gzip.Writer)
		g.zw.Reset(g.ResponseWriter)
		g.ResponseWriter.WriteHeader(g.status)
		_, err := g.zw.Write(g.buf)
		g.buf = nil
		return err
	}
	g.ResponseWriter.WriteHeader(g.status)
	_, err := g.ResponseWriter.Write(g.buf)
	g.buf = nil
	return err
}

func (g *gzipWriter) Flush() {
	if !g.decided {
		if g.status == 0 {
			return // 什么都还没写：没东西可刷
		}
		_ = g.decide(len(g.buf) >= gzipMin)
	}
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) finish() {
	if !g.decided {
		if g.status == 0 {
			return // 处理函数什么都没写：交给 net/http 回空的 200
		}
		_ = g.decide(false)
	}
	if g.zw != nil {
		_ = g.zw.Close()
		g.zw.Reset(io.Discard)
		gzPool.Put(g.zw)
		g.zw = nil
	}
}

// Hijack：反代升级 WebSocket 时要（带 Upgrade 头的请求不进这里，留着以防万一）
func (g *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := g.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }
