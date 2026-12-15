package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var testWeb = fstest.MapFS{
	"index.html": {Data: []byte("<!doctype html><title>t</title>" + strings.Repeat("<p>meow</p>", 200))},
	"js/app.js":  {Data: []byte(strings.Repeat("export const a = 1;\n", 300))},
	"img/x.jpg":  {Data: bytes.Repeat([]byte{0xff, 0xd8, 0x01}, 400)},
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestStaticETagAndGzip(t *testing.T) {
	sf := loadStatic(testWeb)
	h := withGzip(sf)

	// 不支持 gzip：原样
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/js/app.js", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != string(testWeb["js/app.js"].Data) {
		t.Fatalf("原样：%d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || rec.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("头：%v", rec.Header())
	}

	// 支持 gzip：回预压好的那份，内容一致，且只压一层
	req := httptest.NewRequest("GET", "/js/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" || gunzip(t, rec.Body.Bytes()) != string(testWeb["js/app.js"].Data) {
		t.Fatalf("gzip：%v", rec.Header())
	}
	if rec.Body.Len()*5 > len(testWeb["js/app.js"].Data) {
		t.Fatalf("没压小：%d", rec.Body.Len())
	}

	// ETag 对上：304、没有正文
	req = httptest.NewRequest("GET", "/js/app.js", nil)
	req.Header.Set("If-None-Match", `W/`+etag)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("304：%d %d", rec.Code, rec.Body.Len())
	}

	// 目录 → index.html；图片不压；没有的 404；q=0 当不支持
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "<!doctype html>") {
		t.Fatalf("index：%d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/img/x.jpg", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 1200 {
		t.Fatalf("图片：%v %d", rec.Header(), rec.Body.Len())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/nope.js", nil))
	if rec.Code != 404 {
		t.Fatalf("404：%d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/js/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip;q=0, identity")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("q=0 还压了")
	}
}

func TestGzipMiddleware(t *testing.T) {
	big := `{"proxies":"` + strings.Repeat("香港 IEPL 01 ", 500) + `"}`
	mux := http.NewServeMux()
	mux.HandleFunc("/small", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]int{"a": 1}) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "999999") // 反代转来的原长度：压了要去掉
		_, _ = io.WriteString(w, big)
	})
	mux.HandleFunc("/err", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":"内核没在运行"}`)
	})
	mux.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(bytes.Repeat([]byte{1}, 4096))
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := withGzip(mux)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/small"); rec.Header().Get("Content-Encoding") != "" || !strings.Contains(rec.Body.String(), `"a":1`) {
		t.Fatalf("小回包不该压：%v", rec.Header())
	}
	rec := get("/big")
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Length") != "" || gunzip(t, rec.Body.Bytes()) != big {
		t.Fatalf("大回包：%v", rec.Header())
	}
	if rec := get("/err"); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "内核没在运行") {
		t.Fatalf("错误：%d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/bin"); rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 4096 {
		t.Fatal("二进制不该压")
	}
	if rec := get("/empty"); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("204：%d", rec.Code)
	}
}

// 流式回包（逐次 Flush）：每次 Flush 客户端都能马上读到，不会被压缩层憋住
func TestGzipFlushStreams(t *testing.T) {
	step := make(chan struct{})
	srv := httptest.NewServer(withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for i := 0; i < 3; i++ {
			_, _ = io.WriteString(w, `{"up":1,"down":2}`+strings.Repeat(" ", 1100)+"\n")
			w.(http.Flusher).Flush()
			<-step
		}
	})))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip") // 自己设了就不会被 Transport 自动解压
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("没压")
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 17)
	for i := 0; i < 3; i++ {
		done := make(chan error, 1)
		go func() { _, err := io.ReadFull(zr, line); done <- err }()
		select {
		case err := <-done:
			if err != nil || string(line) != `{"up":1,"down":2}` {
				t.Fatalf("第 %d 段：%v %q", i, err, line)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("第 %d 段被憋住了", i)
		}
		_, _ = io.ReadFull(zr, make([]byte, 1101))
		step <- struct{}{}
	}
}

// 新旧对比：go test ./internal/api -bench Static -benchmem
func BenchmarkStaticOld(b *testing.B) {
	h := http.FileServerFS(testWeb)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest("GET", "/js/app.js", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkStaticNew(b *testing.B) {
	h := withGzip(loadStatic(testWeb))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest("GET", "/js/app.js", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
