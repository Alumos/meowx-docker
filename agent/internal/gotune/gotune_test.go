package gotune

import "testing"

func TestResolve(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if p := Resolve("AGENT", env(nil)); p.GOGC != "50" || p.GOMEMLIMIT != "" {
		t.Fatalf("缺省：%+v", p)
	}
	if p := Resolve("CORE", env(nil)); p.GOGC != "50" || p.GOMEMLIMIT != "" {
		t.Fatalf("内核只调 GOGC、不设软上限：%+v", p)
	}
	if p := Resolve("TAILSCALE", env(nil)); p != (Params{}) {
		t.Fatalf("tailscaled 不设缺省：%+v", p)
	}
	// 容器级设了：不再写（子进程继承）
	if p := Resolve("AGENT", env(map[string]string{"GOGC": "200"})); p.GOGC != "" {
		t.Fatalf("容器级：%+v", p)
	}
	if p := Resolve("CORE", env(map[string]string{"MEOWX_CORE_GOMEMLIMIT": "256MiB"})); p.GOMEMLIMIT != "256MiB" || p.GOGC != "50" {
		t.Fatalf("单独给内核：%+v", p)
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
