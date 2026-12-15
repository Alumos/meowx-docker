package gotune

import "testing"

func TestResolve(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if p := Resolve("CORE", env(nil)); p != Defaults["CORE"] {
		t.Fatalf("缺省：%+v", p)
	}
	// 容器级设了：不再写（子进程继承）
	if p := Resolve("CORE", env(map[string]string{"GOGC": "200"})); p.GOGC != "" || p.GOMEMLIMIT != Defaults["CORE"].GOMEMLIMIT {
		t.Fatalf("容器级：%+v", p)
	}
	// 单独给子进程的优先于一切
	if p := Resolve("TAILSCALE", env(map[string]string{"GOGC": "200", "MEOWX_TAILSCALE_GOGC": "off", "MEOWX_TAILSCALE_GOMEMLIMIT": "off"})); p.GOGC != "off" || p.GOMEMLIMIT != "off" {
		t.Fatalf("单独：%+v", p)
	}
}

func TestParseBytes(t *testing.T) {
	for in, want := range map[string]int64{"96MiB": 96 << 20, "1GiB": 1 << 30, "512KiB": 512 << 10, "1000": 1000, "64B": 64} {
		if n, ok := ParseBytes(in); !ok || n != want {
			t.Errorf("%s：%d %v", in, n, ok)
		}
	}
	for _, bad := range []string{"", "MiB", "-1MiB", "12XB"} {
		if _, ok := ParseBytes(bad); ok {
			t.Errorf("%q 应当不认", bad)
		}
	}
}
